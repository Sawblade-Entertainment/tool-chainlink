package main

// The agent-facing conventions of the CLI, shared by every command (they
// mirror blade's, so an agent drives both suites the same way):
//
//  1. Discoverable. `chainlink help --json` describes every command, flag,
//     default and exit code in one call; `chainlink <command> -h` prints one
//     command's usage (add --json for JSON). A command answers -h before it
//     does anything else, because `help --json` runs each command with -h to
//     describe it, so the flags it lists are the flags it parses.
//  2. Machine-readable. Every command takes --json and then prints its result
//     to stdout as one line of JSON. The field names are an interface: add
//     fields, never rename or remove them.
//  3. Stdout is the result. Status lines, hints and warnings go to stderr in
//     JSON mode.
//  4. Never prompts in JSON mode. Missing input is a usage error naming the
//     flag to pass (install --yes, login --token, ...).
//  5. Actionable errors. With --json, an error goes to stderr as
//     {"error": "...", "usage": "...", "code": "..."}. The code names the
//     kind of failure and is never renamed (errcodes.go declares them all).
//  6. Stable exit codes: 0 success, 1 failure, 2 bad usage.
//  7. Forgiving flags. Flags may come before or after positional arguments,
//     with one dash or two (-json, --json). "--" ends the flags.

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// Exit codes. Agents and scripts branch on these, so their meanings never
// change.
const (
	exitOK      = 0
	exitFailure = 1
	exitUsage   = 2
)

// exitCode documents one exit code in `help --json`.
type exitCode struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

var exitCodes = []exitCode{
	{exitOK, "success"},
	{exitFailure, "failure (a failed check, an out-of-sync status and similar exit 1 too, with the result on stdout)"},
	{exitUsage, "bad usage"},
}

// errHelp is returned by a command that printed its help; it is not a failure.
var errHelp = flag.ErrHelp

// usageError is a mistake in how a command was called. It exits 2 and comes
// with the command's usage line.
type usageError struct {
	msg   string
	usage string
	cause error // optional, so errors.Is sees through the usage error
}

func (e *usageError) Error() string { return e.msg }
func (e *usageError) Unwrap() error { return e.cause }

// ---------- JSON mode ----------

var (
	// jsonMode is set when the command was called with --json. Commands then
	// print their result with emitResult, never prompt, and keep stdout for
	// that result.
	jsonMode bool
	// jsonOut is where results go, and cliErr where errors go; variables so
	// tests can capture them.
	jsonOut io.Writer = os.Stdout
	cliErr  io.Writer = os.Stderr

	// preJSONOut and preJSONColor are what uiOut and colorOut were before
	// JSON mode sent status lines to stderr.
	preJSONOut   io.Writer
	preJSONColor bool
)

// setJSONMode turns JSON mode on or off. In JSON mode status lines, hints and
// prompts go to stderr, so stdout holds only the result.
func setJSONMode(on bool) {
	switch {
	case on && !jsonMode:
		preJSONOut, preJSONColor = uiOut, colorOut
		uiOut, colorOut = os.Stderr, colorStderr
	case !on && jsonMode:
		uiOut, colorOut = preJSONOut, preJSONColor
	}
	jsonMode = on
}

// emitResult prints v to stdout as one line of JSON when in JSON mode, and
// does nothing otherwise (the text output has already been shown by then).
func emitResult(v any) error {
	if !jsonMode {
		return nil
	}
	return encodeJSONLine(jsonOut, v)
}

// encodeJSONLine writes v as one line of JSON, leaving <, > and & as they are
// rather than escaping them for HTML.
func encodeJSONLine(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// wantsJSON reports whether args ask for JSON, for the places that can't
// parse flags (an unknown command).
func wantsJSON(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "-json", "--json":
			return true
		}
	}
	return false
}

// ---------- Flags ----------

// commonFlags are the flags every command takes. Help lists them once for the
// whole CLI rather than under each command.
var commonFlags = []flagHelp{
	{Name: "h", Type: "bool", Usage: "Show the command's usage and flags (with --json: as JSON)"},
	{Name: "json", Type: "bool", Usage: "Print the result, or the error, as JSON"},
}

// commandHelp describes a command: what `chainlink <command> -h --json` prints.
type commandHelp struct {
	Name    string     `json:"name"`
	Summary string     `json:"summary,omitempty"`
	Usage   string     `json:"usage"`
	Flags   []flagHelp `json:"flags,omitempty"`
}

// flagHelp describes one flag.
type flagHelp struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Type    string   `json:"type"`
	Default string   `json:"default,omitempty"`
	Usage   string   `json:"usage"`
}

// helpSink, when set, receives a command's help instead of it being printed.
// `help --json` sets it while it runs each command with -h.
var helpSink *commandHelp

// cmdFlags parses a command's arguments. It is a flag.FlagSet that also
// handles the common flags, takes flags before or after positional arguments,
// and turns bad arguments into usage errors.
type cmdFlags struct {
	*flag.FlagSet
	usage      string   // "chainlink <name> <synopsis>"
	help, json bool     // the common flags
	args       []string // positional arguments
}

// newFlags returns the flags of the command called name. synopsis is what
// follows the name in its usage line, such as "[-p <port>]".
func newFlags(name, synopsis string) *cmdFlags {
	f := &cmdFlags{
		FlagSet: flag.NewFlagSet(name, flag.ContinueOnError),
		usage:   strings.TrimSpace("chainlink " + name + " " + synopsis),
	}
	f.SetOutput(io.Discard) // Parse reports errors as usage errors instead
	f.BoolVar(&f.help, "h", false, "")
	f.BoolVar(&f.help, "help", false, "")
	f.BoolVar(&f.json, "json", false, "")
	return f
}

// Parse parses args. With -h it prints the help and returns errHelp, and
// --json turns on JSON mode. A bad flag returns a usage error.
func (f *cmdFlags) Parse(args []string) error {
	f.args = nil
	err := f.parse(args)
	if helpSink == nil { // describing a command must not change the caller's mode
		// Also look through args, since parsing stops at the first bad flag
		// and may not have reached --json: the error is still reported as JSON.
		setJSONMode(f.json || wantsJSON(args))
	}
	switch {
	case err != nil:
		return f.Usagef("%v", err)
	case f.help:
		f.printHelp()
		return errHelp
	}
	return nil
}

// parse parses flags wherever they appear among args, where flag.FlagSet
// stops at the first positional argument. "--" ends the flags.
func (f *cmdFlags) parse(args []string) error {
	for {
		if err := f.FlagSet.Parse(args); err != nil {
			return err
		}
		rest := f.FlagSet.Args()
		used := len(args) - len(rest)
		if len(rest) == 0 || (used > 0 && args[used-1] == "--") {
			f.args = append(f.args, rest...)
			return nil
		}
		f.args = append(f.args, rest[0])
		args = rest[1:]
	}
}

// Args returns the positional arguments, wherever they were among the flags.
func (f *cmdFlags) Args() []string { return f.args }

// NArg returns the number of positional arguments.
func (f *cmdFlags) NArg() int { return len(f.args) }

// Arg returns the i'th positional argument, or "" if there is none.
func (f *cmdFlags) Arg(i int) string {
	if i < 0 || i >= len(f.args) {
		return ""
	}
	return f.args[i]
}

// Usagef returns a usage error with the command's usage line, for arguments
// that parse but don't make sense.
func (f *cmdFlags) Usagef(format string, a ...any) error {
	return &usageError{msg: fmt.Sprintf(format, a...), usage: f.usage}
}

// NoArgs returns a usage error if any positional argument was given.
func (f *cmdFlags) NoArgs() error {
	if f.NArg() > 0 {
		return f.Usagef("unexpected argument %q", f.Arg(0))
	}
	return nil
}

// Help describes the command and its own flags, leaving out the common ones.
// Flags that share a value (-p and --port) are listed once, with aliases.
func (f *cmdFlags) Help() commandHelp {
	h := commandHelp{Name: f.Name(), Usage: f.usage}
	var listed []*flag.Flag
	f.VisitAll(func(fl *flag.Flag) {
		switch fl.Name {
		case "h", "help", "json":
			return
		}
		for i, prev := range listed {
			if prev.Value == fl.Value {
				// Same variable, so an alias: the longer name leads.
				if len(fl.Name) > len(prev.Name) {
					h.Flags[i].Aliases = append(h.Flags[i].Aliases, h.Flags[i].Name)
					h.Flags[i].Name = fl.Name
				} else {
					h.Flags[i].Aliases = append(h.Flags[i].Aliases, fl.Name)
				}
				return
			}
		}
		typ, usage := flag.UnquoteUsage(fl)
		if b, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			typ = "bool"
		}
		def := fl.DefValue
		switch def {
		case "false", "0", "0s":
			def = ""
		}
		listed = append(listed, fl)
		h.Flags = append(h.Flags, flagHelp{Name: fl.Name, Type: typ, Default: def, Usage: usage})
	})
	return h
}

// printHelp prints the command's help: to helpSink if one is set, as JSON in
// JSON mode, otherwise as text.
func (f *cmdFlags) printHelp() {
	h := f.Help()
	if helpSink != nil {
		*helpSink = h
		return
	}
	if jsonMode {
		encodeJSONLine(jsonOut, h)
		return
	}
	writeCommandHelp(os.Stdout, h)
}

// writeCommandHelp prints h as text.
func writeCommandHelp(w io.Writer, h commandHelp) {
	fmt.Fprintf(w, "%s %s\n", paint(detectColor(os.Stdout), "Usage:", sgrBold), h.Usage)
	if len(h.Flags) == 0 {
		return
	}
	rows := make([][2]string, len(h.Flags))
	width := 0
	for i, fl := range h.Flags {
		name := "--" + fl.Name
		for _, a := range fl.Aliases {
			name = "-" + a + ", " + name
		}
		if fl.Type != "bool" {
			name += " <" + fl.Type + ">"
		}
		usage := fl.Usage
		if fl.Default != "" {
			def := fl.Default
			if fl.Type == "string" {
				def = strconv.Quote(def)
			}
			usage += " (default " + def + ")"
		}
		rows[i] = [2]string{name, usage}
		width = max(width, len(name))
	}
	fmt.Fprintf(w, "\n%s\n", paint(detectColor(os.Stdout), "Flags:", sgrBold))
	for _, r := range rows {
		fmt.Fprintf(w, "  %-*s  %s\n", width, r[0], r[1])
	}
}

// ---------- Commands ----------

// command is one chainlink command.
type command struct {
	name    string
	summary string
	context string // what the command was doing, to start an error message
	// early commands run until interrupted, so they show a known update
	// notice before running rather than after.
	early bool
	run   func(args []string) error
}

// describeCommand describes c by running it with -h, so what help lists is
// what the command parses.
func describeCommand(c command) commandHelp {
	var h commandHelp
	prev := helpSink
	helpSink = &h
	defer func() { helpSink = prev }()
	_ = c.run([]string{"-h"})
	if h.Name == "" { // a command that never reached its flags
		h = commandHelp{Name: c.name, Usage: "chainlink " + c.name}
	}
	h.Summary = c.summary
	return h
}

// suiteHelp describes the whole CLI for `chainlink help --json`, so an agent
// can learn every command in one call.
type suiteHelp struct {
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	Usage       string        `json:"usage"`
	Commands    []commandHelp `json:"commands"`
	CommonFlags []flagHelp    `json:"common_flags"`
	ExitCodes   []exitCode    `json:"exit_codes"`
	ErrorCodes  []codeInfo    `json:"error_codes"` // every "code" an error or result can carry
}

func describeSuite() suiteHelp {
	h := suiteHelp{
		Name:        "chainlink",
		Version:     chainlinkVersion,
		Usage:       "chainlink <command> [args] [--json]",
		CommonFlags: commonFlags,
		ExitCodes:   exitCodes,
		ErrorCodes:  errorCodes,
	}
	for _, c := range commands() {
		h.Commands = append(h.Commands, describeCommand(c))
	}
	return h
}

func findCommand(name string) (command, bool) {
	for _, c := range commands() {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// unknownCommand names the commands there are, so the caller can retry
// without a round trip through help.
func unknownCommand(name string) error {
	var names []string
	for _, c := range commands() {
		names = append(names, c.name)
	}
	return withCode(codeUnknownCommand, &usageError{
		msg:   fmt.Sprintf("unknown command %q (commands: %s)", name, strings.Join(names, ", ")),
		usage: "chainlink <command> [args] [--json]",
	})
}

// handleHelp is `chainlink help [command]`.
func handleHelp(args []string) error {
	f := newFlags("help", "[command]")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 1 {
		return f.Usagef("expected at most one command, got %d", f.NArg())
	}
	if f.NArg() == 1 {
		c, ok := findCommand(f.Arg(0))
		if !ok {
			return unknownCommand(f.Arg(0))
		}
		h := describeCommand(c)
		if jsonMode {
			return emitResult(h)
		}
		fmt.Fprintf(os.Stdout, "%s\n\n", h.Summary)
		writeCommandHelp(os.Stdout, h)
		return nil
	}
	if jsonMode {
		return emitResult(describeSuite())
	}
	printUsage()
	return nil
}

// ---------- Reporting errors ----------

// quietError reports whether err is a failure whose result is already on
// stdout, so exiting 1 is all there is left to do.
func quietError(err error) bool {
	return errors.Is(err, errNotInSync) || errors.Is(err, errCheckFailed) || errors.Is(err, errNotLoggedIn) || errors.Is(err, errAudioCheckFailed)
}

// report prints err to stderr, as JSON in JSON mode, and returns the exit
// code for it. context starts the message ("installing: ..."). The JSON form
// carries the error's code when it has one (see errcodes.go).
func report(context string, err error) int {
	if err == nil || errors.Is(err, errHelp) {
		return exitOK
	}
	if quietError(err) {
		return exitFailure
	}
	code, usage := exitFailure, ""
	var ue *usageError
	if errors.As(err, &ue) {
		code, usage = exitUsage, ue.usage
		context = "" // a usage error says what is wrong by itself
	}
	msg := err.Error()
	if context != "" {
		msg = context + ": " + msg
	}

	if jsonMode {
		encodeJSONLine(cliErr, struct {
			Error string    `json:"error"`
			Usage string    `json:"usage,omitempty"`
			Code  errorCode `json:"code,omitempty"`
		}{msg, usage, errorCodeOf(err)})
		return code
	}
	if usage != "" {
		fmt.Fprintf(cliErr, "%s %s\n%s %s\n", paint(colorStderr, "error:", sgrBold, sgrRed), msg,
			paint(colorStderr, "usage:", sgrBold, sgrYellow), usage)
		return code
	}
	fmt.Fprintf(cliErr, "%s %s\n", paint(colorStderr, "error:", sgrBold, sgrRed), msg)
	return code
}
