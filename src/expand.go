package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
)

// `chainlink expand <file>` prints a script as serve and build send it to
// Studio: with the --!strict header, the macro helpers and a Service's or
// Controller's `mod` wrapper. It goes through expandScript, the transform
// serve and build use, so what it prints is what Studio has. With --line it
// answers the question that output is usually read for: which line of the
// file is line N of an error or stack frame in Studio.

// expandOut is where the script (or, with --line, the answer) goes in text
// mode; a variable so tests can capture it.
var expandOut io.Writer = os.Stdout

// expandResult is what `chainlink expand --json` prints.
type expandResult struct {
	File     string      `json:"file"`           // relative to the project, with forward slashes; absolute for an installed package's file
	Instance string      `json:"instance"`       // the script in Studio, as a stack trace names it
	Class    string      `json:"class"`          // Script, LocalScript or ModuleScript
	Offset   int         `json:"offset"`         // Studio line = file line + offset: 3, or 0 when nothing was added
	Macros   []string    `json:"macros"`         // helpers injected ahead of the file's first line: use, new, asset
	Wrapped  bool        `json:"wrapped"`        // a Service or Controller: local mod = {} ... return mod
	Lines    int         `json:"lines"`          // lines of source
	Source   string      `json:"source"`         // the script as Studio gets it
	Line     *expandLine `json:"line,omitempty"` // with --line
}

// What a Studio line is, and what injected code can share file line 1's.
const (
	lineSource     = "source"       // a line of the file
	lineHeader     = "header"       // --!strict, --!native or --!optimize 2
	lineMacro      = "macro_helper" // function use/new/asset
	lineModWrapper = "mod_wrapper"  // local mod = {} or return mod
)

// expandLine is what one line of the script in Studio is.
type expandLine struct {
	Studio   int    `json:"studio"`              // the line asked about
	Kind     string `json:"kind"`                // source, header or mod_wrapper
	FileLine int    `json:"file_line,omitempty"` // for source: the line of the file
	Location string `json:"location,omitempty"`  // for source: file:line
	// Injected code that shares the Studio line with file line 1
	// (macro_helper, mod_wrapper). A stack frame there named use, new or asset
	// is the helper, not the file's line.
	Injected []string `json:"injected,omitempty"`
	Text     string   `json:"text"` // the line in Studio
}

// studioLine says what line n (from 1) of e's Source is, for a file of
// fileLines lines. ok is false when the script has no such line.
func (e expansion) studioLine(n, fileLines int) (l expandLine, ok bool) {
	lines := strings.Split(e.Source, "\n")
	if n < 1 || n > len(lines) {
		return expandLine{}, false
	}
	l = expandLine{Studio: n, Text: strings.TrimSuffix(lines[n-1], "\r")}
	switch fileLine := n - e.Offset; {
	case fileLine < 1:
		l.Kind = lineHeader
	case fileLine > fileLines:
		l.Kind = lineModWrapper // the `return mod` after the file's last line
	default:
		l.Kind, l.FileLine = lineSource, fileLine
		if fileLine == 1 {
			if len(e.Macros) > 0 {
				l.Injected = append(l.Injected, lineMacro)
			}
			if e.Wrapped {
				l.Injected = append(l.Injected, lineModWrapper)
			}
		}
	}
	return l, true
}

// handleExpand prints file as Studio gets it. studioLine, when not 0, is a
// line number from Studio to map back to the file instead.
func handleExpand(file string, studioLine int) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return err
	}
	if _, err := os.Stat(file); err != nil {
		return err
	}
	cfg := loadConfig()

	rel, known := syncRelPath(root, cfg.Packages, abs)
	var c Classified
	if known {
		c = classify(cfg, rel, false)
	}
	if !c.Syncable {
		return expandNotSynced(cfg, file, rel, known)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	e := expandScript(cfg, string(data), rel)

	shown := rel
	if strings.HasPrefix(rel, pkgPrefix) {
		// Like the sourcemap, a package's files go by their absolute paths.
		shown = abs
	}
	res := expandResult{
		File:     shown,
		Instance: c.Target + "." + strings.Join(c.InstancePath, "."),
		Class:    c.ClassName,
		Offset:   e.Offset,
		Macros:   append([]string{}, e.Macros...),
		Wrapped:  e.Wrapped,
		Lines:    strings.Count(e.Source, "\n") + 1,
		Source:   e.Source,
	}
	if studioLine != 0 {
		l, ok := e.studioLine(studioLine, strings.Count(string(data), "\n")+1)
		if !ok {
			return fmt.Errorf("%s has %d lines in Studio, so there is no line %d; if Studio shows one, it has another version of the script (run chainlink status --wait)", shown, res.Lines, studioLine)
		}
		if l.Kind == lineSource {
			l.Location = fmt.Sprintf("%s:%d", shown, l.FileLine)
		}
		res.Line = &l
	}

	if jsonMode {
		return emitResult(res)
	}
	if res.Line != nil {
		fmt.Fprintln(expandOut, res.Line.describe(res))
		if note := res.Line.sharedNote(res); note != "" {
			fmt.Fprintf(os.Stderr, "%s %s\n", paint(colorStderr, "note:", sgrBold, sgrCyan), note)
		}
		return nil
	}
	// The summary goes first, and to stderr: stdout is the script and nothing
	// else, byte for byte, so it can be piped or compared.
	fmt.Fprintln(os.Stderr, paint(colorStderr, res.summary(), sgrDim))
	fmt.Fprint(expandOut, e.Source)
	if f, ok := expandOut.(*os.File); ok && !strings.HasSuffix(e.Source, "\n") && term.IsTerminal(int(f.Fd())) {
		fmt.Fprintln(f) // keep the shell prompt off the script's last line
	}
	return nil
}

// expandNotSynced explains why serve and build never send a script to Studio.
// rel is its synced path when known; arg is the path as it was given.
func expandNotSynced(cfg ProjectConfig, arg, rel string, known bool) error {
	if known {
		if _, bootstrapped, ok := rootInit(cfg, rel); ok && bootstrapped {
			return fmt.Errorf("%s is not synced: the init script of %s/ is ChainLink's embedded bootstrap", rel, relParent(rel))
		}
		if _, _, _, _, inRoot := mapPath(cfg, rel); inRoot {
			return fmt.Errorf("%s is not synced: an init file at the top of %s/ has no folder to become", rel, relParent(rel))
		}
		arg = rel
	}
	var roots []string
	for _, r := range cfg.Roots {
		roots = append(roots, r.Dir+"/")
	}
	hint := ""
	if !fileExists(chainTomlName) {
		hint = fmt.Sprintf(" (there is no %s in this folder: run chainlink expand in the project folder)", chainTomlName)
	}
	return fmt.Errorf("%s is not in a synced folder (%s), so serve and build never send it to Studio and add nothing to it: it runs as written, without macros, and its line numbers are its own%s",
		arg, strings.Join(roots, ", "), hint)
}

// describe is the --line answer in text mode: file:line for a line of the
// file, otherwise what the injected line is.
func (l expandLine) describe(res expandResult) string {
	switch l.Kind {
	case lineHeader:
		return fmt.Sprintf("header: Studio line %d (%s) is one of the %d lines ChainLink adds above %s", l.Studio, l.Text, res.Offset, res.File)
	case lineModWrapper:
		return fmt.Sprintf("mod wrapper: Studio line %d (%s) is added by ChainLink after the last line of %s", l.Studio, l.Text, res.File)
	}
	return l.Location
}

// sharedNote says what injected code is on the same Studio line as the
// file's first line, or "" if none is.
func (l expandLine) sharedNote(res expandResult) string {
	if len(l.Injected) == 0 {
		return ""
	}
	note := fmt.Sprintf("Studio line %d also starts with injected code (%s).", l.Studio, injectedList(res))
	if len(res.Macros) > 0 {
		note += fmt.Sprintf(" A stack frame there named %s is the helper, not %s: the next frame is the line that called it.", orList(res.Macros), l.Location)
	}
	return note
}

// summary is the line above the script in text mode: where the script is in
// Studio and how its line numbers relate to the file's.
func (res expandResult) summary() string {
	head := fmt.Sprintf("%s -> %s (%s): ", res.File, res.Instance, res.Class)
	if res.Offset == 0 && len(res.Macros) == 0 && !res.Wrapped {
		why := "the file starts with --!strict"
		if filepath.IsAbs(res.File) { // only an installed package's file goes by its absolute path
			why = "an installed package's scripts are sent as they are"
		}
		return head + "nothing added (" + why + "), so Studio's line numbers are the file's"
	}
	added := fmt.Sprintf("Studio line N is file line N-%d", res.Offset)
	if inj := injectedList(res); inj != "" {
		added += fmt.Sprintf("; Studio line %d starts with %s", res.Offset+1, inj)
	}
	if res.Wrapped {
		added += fmt.Sprintf("; `return mod` is Studio line %d", res.Lines)
	}
	return head + added
}

// injectedList names the code injected ahead of the file's first line.
func injectedList(res expandResult) string {
	var parts []string
	if len(res.Macros) > 0 {
		noun := "helper"
		if len(res.Macros) > 1 {
			noun = "helpers"
		}
		parts = append(parts, fmt.Sprintf("the %s %s", wordList(res.Macros, "and"), noun))
	}
	if res.Wrapped {
		parts = append(parts, "`local mod = {}`")
	}
	return strings.Join(parts, ", then ")
}

// orList joins names as "use", "use or new", "use, new or asset".
func orList(names []string) string { return wordList(names, "or") }

// wordList joins names with commas and word before the last one.
func wordList(names []string, word string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + word + " " + names[len(names)-1]
}
