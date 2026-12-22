package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// `chainlink check` type-checks and lints the project without Studio, so an
// agent (or a script) finds mistakes before it syncs and play-tests.
//
// luau-lsp analyzes a temporary copy of the project in which each literal
// `use "..."` and `new "..."`, and each `use(instance)`, is replaced on the
// same line by what it resolves to at runtime (a require, game:GetService or
// Instance.new). The macros are typed `any`, so without this every module
// they load would be untyped and its exported types unknown. Line numbers
// match the files on disk, and columns are mapped back.

const (
	// defaultLuauLspSpec is used when chain.toml has no luau-lsp tool.
	defaultLuauLspSpec = "JohnnyMorganz/luau-lsp@1.70.1"
	// robloxTypesMaxAge is how long the downloaded Roblox API types are used
	// before they are fetched again.
	robloxTypesMaxAge = 7 * 24 * time.Hour
)

// robloxTypesURL is luau-lsp's Roblox API definitions at the security level
// game scripts run at (the VS Code extension downloads the same files).
var robloxTypesURL = "https://raw.githubusercontent.com/JohnnyMorganz/luau-lsp/main/scripts/globalTypes.None.d.luau"

var checkOut io.Writer = os.Stdout

// errCheckFailed makes `chainlink check` exit 1 without an "error:" line when
// it already printed the problems.
var errCheckFailed = errors.New("check found errors")

// CheckDiagnostic is one problem found by luau-lsp or selene.
type CheckDiagnostic struct {
	File     string `json:"file"` // relative to the project, with forward slashes
	Line     int    `json:"line"`
	Column   int    `json:"column"`
	Severity string `json:"severity"` // "error" or "warning"
	Code     string `json:"code"`     // e.g. TypeError, LocalUnused, unused_variable
	Message  string `json:"message"`
	Source   string `json:"source"` // "luau-lsp" or "selene"
}

type CheckResult struct {
	Files       int               `json:"files"`
	Errors      int               `json:"errors"`
	Warnings    int               `json:"warnings"`
	Diagnostics []CheckDiagnostic `json:"diagnostics"`
	Skipped     []string          `json:"skipped,omitempty"` // checks that did not run, and why
	// Code is check-failed when there are errors (see errcodes.go), and
	// absent otherwise.
	Code errorCode `json:"code,omitempty"`
}

func handleCheck(args []string) error {
	fset := newFlags("check", "[paths]")
	if err := fset.Parse(args); err != nil {
		return err
	}
	if !fileExists(chainTomlName) {
		return codedf(codeNotAProject, "no %s here; run chainlink check in the project folder", chainTomlName)
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	filters, err := checkFilters(root, fset.Args())
	if err != nil {
		return err
	}

	res, err := runCheck(root, filters)
	if err != nil {
		return err
	}
	return reportCheck(res)
}

// reportCheck prints res, and fails with errCheckFailed if it has errors.
func reportCheck(res CheckResult) error {
	if res.Errors > 0 {
		res.Code = codeCheckFailed
	}
	if jsonMode {
		if err := encodeJSONLine(checkOut, res); err != nil {
			return err
		}
	} else {
		printCheck(checkOut, res)
	}
	if res.Errors > 0 {
		return errCheckFailed
	}
	return nil
}

// checkFilters turns the path arguments into project-relative slash paths.
func checkFilters(root string, args []string) ([]string, error) {
	var out []string
	for _, a := range args {
		abs, err := filepath.Abs(a)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(abs); err != nil {
			return nil, fmt.Errorf("%s: %w", a, err)
		}
		if !isUnder(root, abs) {
			return nil, fmt.Errorf("%s is outside the project", a)
		}
		rel, _ := filepath.Rel(root, abs)
		out = append(out, filepath.ToSlash(rel))
	}
	return out, nil
}

// matchesFilters reports whether rel is one of filters or inside one of them.
func matchesFilters(rel string, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, f := range filters {
		if f == "." || rel == f || strings.HasPrefix(rel, f+"/") {
			return true
		}
	}
	return false
}

func runCheck(root string, filters []string) (CheckResult, error) {
	res := CheckResult{Diagnostics: []CheckDiagnostic{}}
	var chain ChainLinkConfig
	if _, err := toml.DecodeFile(filepath.Join(root, chainTomlName), &chain); err != nil {
		return res, fmt.Errorf("could not read %s: %w", chainTomlName, chainTomlError(err))
	}
	cfg := loadConfig()

	diags, files, err := runLuauLsp(root, cfg, chain, filters)
	if err != nil {
		return res, err
	}
	res.Files = files
	res.Diagnostics = append(res.Diagnostics, diags...)

	selene, skipped, err := runSelene(root, cfg, chain, filters)
	if err != nil {
		return res, err
	}
	if skipped != "" {
		res.Skipped = append(res.Skipped, skipped)
	}
	res.Diagnostics = append(res.Diagnostics, selene...)

	res.Diagnostics = sortCheckDiagnostics(res.Diagnostics)
	for _, d := range res.Diagnostics {
		if d.Severity == "error" {
			res.Errors++
		} else {
			res.Warnings++
		}
	}
	return res, nil
}

func sortCheckDiagnostics(ds []CheckDiagnostic) []CheckDiagnostic {
	slices.SortStableFunc(ds, func(a, b CheckDiagnostic) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if a.Column != b.Column {
			return a.Column - b.Column
		}
		// So identical diagnostics end up next to each other for Compact.
		return strings.Compare(a.Code+a.Message, b.Code+b.Message)
	})
	return slices.Compact(ds)
}

func printCheck(w io.Writer, res CheckResult) {
	for _, d := range res.Diagnostics {
		color := sgrYellow
		if d.Severity == "error" {
			color = sgrRed
		}
		sev := paint(colorOut, d.Severity+"["+d.Code+"]", sgrBold, color)
		msg := strings.ReplaceAll(d.Message, "\n", "\n    ")
		fmt.Fprintf(w, "%s:%d:%d: %s: %s\n", d.File, d.Line, d.Column, sev, msg)
	}
	for _, s := range res.Skipped {
		fmt.Fprintf(w, "%s %s\n", statusVerb(colorOut, "Skipped", sgrBlue), s)
	}
	if res.Errors > 0 {
		failed := map[string]bool{}
		for _, d := range res.Diagnostics {
			if d.Severity == "error" {
				failed[d.File] = true
			}
		}
		fmt.Fprintf(w, "%s %d of %d file(s): %d error(s), %d warning(s)\n", statusVerb(colorOut, "Failed", sgrRed),
			len(failed), res.Files, res.Errors, res.Warnings)
		return
	}
	fmt.Fprintf(w, "%s %d file(s): %d error(s), %d warning(s)\n", statusVerb(colorOut, "Checked", sgrGreen),
		res.Files, res.Errors, res.Warnings)
}

// ---------- luau-lsp ----------

// toolSpecFor returns the chain.toml spec of a tool, matching its name without case.
func toolSpecFor(chain ChainLinkConfig, name string) (spec, key string, ok bool) {
	for k, s := range chain.Tools {
		if strings.EqualFold(k, name) {
			return s, k, true
		}
	}
	return "", "", false
}

func runLuauLsp(root string, cfg ProjectConfig, chain ChainLinkConfig, filters []string) ([]CheckDiagnostic, int, error) {
	spec, alias, ok := toolSpecFor(chain, "luau-lsp")
	if !ok {
		spec, alias = defaultLuauLspSpec, "luau-lsp"
	}
	bin, err := toolBinary(spec, alias)
	if err != nil {
		return nil, 0, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, 0, fmt.Errorf("failed to get home directory: %w", err)
	}
	robloxTypes, err := robloxTypeDefinitions(home)
	if err != nil {
		return nil, 0, err
	}

	tmp, err := os.MkdirTemp("", "chainlink-check-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(tmp)
	// luau-lsp prints resolved paths (/private/var/... on macOS).
	if resolved, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = resolved
	}
	shadow := filepath.Join(tmp, "project")

	sm := buildSourcemap(cfg, root)
	files, edits, err := writeCheckShadow(root, shadow, cfg, sm, filters)
	if err != nil {
		return nil, 0, err
	}
	if len(files) == 0 {
		return nil, 0, nil
	}

	smPath := filepath.Join(tmp, "sourcemap.json")
	luaurcPath := filepath.Join(tmp, "base.luaurc")
	globalsPath := filepath.Join(tmp, "globals.d.luau")
	smData, err := json.Marshal(sm)
	if err != nil {
		return nil, 0, err
	}
	globals, err := projectGlobals(root)
	if err != nil {
		return nil, 0, err
	}
	for p, data := range map[string][]byte{
		smPath: smData,
		// Serve puts --!strict on every script, so check them in strict mode
		// too. A .luaurc in the project still overrides this.
		luaurcPath:  []byte(`{"languageMode": "strict"}`),
		globalsPath: globals,
	} {
		if err := os.WriteFile(p, data, 0644); err != nil {
			return nil, 0, err
		}
	}

	args := []string{
		"analyze",
		"--platform=roblox",
		"--formatter=plain",
		"--sourcemap=" + smPath,
		"--base-luaurc=" + luaurcPath,
		"--definitions=@roblox=" + robloxTypes,
		"--definitions=@chainlink=" + globalsPath,
	}
	settingsPath := filepath.Join(tmp, "settings.json")
	if err := os.WriteFile(settingsPath, checkSettings(root), 0644); err != nil {
		return nil, 0, err
	}
	args = append(args, "--settings="+settingsPath)
	args = append(args, files...)

	cmd := exec.Command(bin, args...)
	cmd.Dir = shadow
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()

	diags, toolErrs := parseLuauLspOutput(out.String(), shadow, edits)
	keep := map[string]bool{}
	for _, f := range files {
		keep[f] = true
	}
	var kept []CheckDiagnostic
	for _, d := range diags {
		// Problems in packages and in files outside the filters are not reported.
		if keep[d.File] {
			kept = append(kept, d)
		}
	}
	for _, e := range toolErrs {
		warnf("luau-lsp: %s", e)
	}
	// plain output exits 0 even with problems, so a failure here means it did not run.
	if runErr != nil && len(diags) == 0 {
		msg := strings.TrimSpace(out.String())
		return nil, 0, fmt.Errorf("luau-lsp analyze failed: %v\n%s", runErr, msg)
	}
	return kept, len(files), nil
}

// checkSettings returns the luau-lsp settings for a check: the project's
// .vscode/settings.json, so a check reports what the editor does (FFlags,
// definition files, the new solver if enabled there), or {} without one.
//
// luau-lsp's defaults are kept on purpose. With them `game`, `script` and
// `workspace` are `any`, so services from `use "Service"` are untyped, as in
// the editor. Strict DataModel types make an instance from the sourcemap
// impossible to reparent (`clone.Parent = workspace` is an error), and the
// new solver reports hundreds of errors in typical projects (Vide's create,
// for one).
func checkSettings(root string) []byte {
	p := filepath.Join(root, ".vscode", "settings.json")
	data, err := os.ReadFile(p)
	if err != nil {
		return []byte("{}")
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		warnf("%s is not plain JSON (%v), so luau-lsp settings from it are not used", filepath.Join(".vscode", "settings.json"), err)
		return []byte("{}")
	}
	return data
}

// projectGlobals returns the project's declarations of the ChainLink globals,
// or ChainLink's built-in ones.
func projectGlobals(root string) ([]byte, error) {
	if data, err := os.ReadFile(filepath.Join(root, ".vscode", "globals.d.luau")); err == nil {
		return data, nil
	}
	return globalsDecl, nil
}

// robloxTypeDefinitions returns the cached Roblox API types, downloading them
// when they are missing or older than robloxTypesMaxAge.
func robloxTypeDefinitions(home string) (string, error) {
	dir := filepath.Join(home, ".chainlink", "cache", "luau-lsp")
	dest := filepath.Join(dir, "globalTypes.None.d.luau")
	info, statErr := os.Stat(dest)
	if statErr == nil && time.Since(info.ModTime()) < robloxTypesMaxAge {
		return dest, nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	status("Downloading", sgrCyan, "Roblox API types for luau-lsp")
	tmp := dest + ".download"
	if err := downloadFile(robloxTypesURL, tmp); err != nil {
		if statErr == nil {
			warnf("could not refresh the Roblox API types (%v); using the copy from %s", err, info.ModTime().Format("2006-01-02"))
			return dest, nil
		}
		return "", fmt.Errorf("could not download the Roblox API types from %s: %w", robloxTypesURL, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return dest, nil
}

// lineEdit is one same-line replacement made in the checked copy of a file,
// as 0-based byte offsets within the line.
type lineEdit struct{ oStart, oEnd, nStart, nEnd int }

// fileEdits maps a 1-based line to its edits, in order.
type fileEdits map[int][]lineEdit

// originalColumn maps a 1-based column in the rewritten line back to the file.
func (fe fileEdits) originalColumn(line, col int) int {
	c := col - 1
	shift := 0
	for _, e := range fe[line] {
		if c < e.nStart {
			break
		}
		if c < e.nEnd {
			return e.oStart + 1
		}
		shift += (e.nEnd - e.nStart) - (e.oEnd - e.oStart)
	}
	return c - shift + 1
}

// writeCheckShadow copies the project's synced files under shadow, rewriting
// the macros in scripts. It returns the scripts to analyze (relative, slash
// paths) and the edits made per file.
func writeCheckShadow(root, shadow string, cfg ProjectConfig, sm *SourcemapNode, filters []string) ([]string, map[string]fileEdits, error) {
	var files []string
	edits := map[string]fileEdits{}

	var paths []string
	var walk func(n *SourcemapNode)
	walk = func(n *SourcemapNode) {
		for _, p := range n.FilePaths {
			if !filepath.IsAbs(p) && p != chainTomlName {
				paths = append(paths, p)
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(sm)

	for _, rel := range paths {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, nil, err
		}
		lower := strings.ToLower(rel)
		isScript := strings.HasSuffix(lower, ".luau") || strings.HasSuffix(lower, ".lua")
		if isScript {
			// Generated scripts are still copied, so requires of them resolve.
			analyze := matchesFilters(rel, filters) && !isGeneratedScript(data)
			src, fe := checkSource(cfg, string(data), rel)
			data = []byte(src)
			if len(fe) > 0 {
				edits[rel] = fe
			}
			if analyze {
				files = append(files, rel)
			}
		}
		if err := writeShadowFile(shadow, rel, data); err != nil {
			return nil, nil, err
		}
	}

	// Copy .luaurc files (aliases, language mode) and the definition files in
	// .vscode, which the editor settings name relative to the project.
	var extra []string
	if fileExists(filepath.Join(root, ".luaurc")) {
		extra = append(extra, ".luaurc")
	}
	if entries, err := os.ReadDir(filepath.Join(root, ".vscode")); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".luau") {
				extra = append(extra, ".vscode/"+e.Name())
			}
		}
	}
	for _, r := range cfg.Roots {
		dir := filepath.Join(root, r.Dir)
		if !dirExists(dir) {
			continue
		}
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && d.Name() == ".luaurc" {
				rel, _ := filepath.Rel(root, p)
				extra = append(extra, filepath.ToSlash(rel))
			}
			return nil
		})
	}
	for _, rel := range extra {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return nil, nil, err
		}
		if err := writeShadowFile(shadow, rel, data); err != nil {
			return nil, nil, err
		}
	}
	slices.Sort(files)
	return files, edits, nil
}

// generatedMarker starts the comment a code generator writes near the top of
// its output, such as Blink's "-- File generated by Blink v0.18.9 (...)".
const generatedMarker = "-- File generated by "

// isGeneratedScript reports whether a script was written by a code generator
// (Blink's networking modules), which check does not report on: its problems
// are not the project's to fix, and it is regenerated from its own source.
func isGeneratedScript(data []byte) bool {
	lines := strings.SplitN(string(data[:min(len(data), 2048)]), "\n", 16)
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), generatedMarker) {
			return true
		}
	}
	return false
}

// dropGeneratedFiles removes diagnostics in generated scripts (see isGeneratedScript).
func dropGeneratedFiles(root string, diags []CheckDiagnostic) []CheckDiagnostic {
	generated := map[string]bool{}
	return slices.DeleteFunc(diags, func(d CheckDiagnostic) bool {
		g, seen := generated[d.File]
		if !seen {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(d.File)))
			g = err == nil && isGeneratedScript(data)
			generated[d.File] = g
		}
		return g
	})
}

func writeShadowFile(shadow, rel string, data []byte) error {
	p := filepath.Join(shadow, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0644)
}

// checkSource is parseScript for analysis: it rewrites the macros the build
// would inject (keeping every line where it is) and gives a Service or
// Controller the `return mod` the build adds.
func checkSource(cfg ProjectConfig, source, rel string) (string, fileEdits) {
	out, fe := rewriteMacros(source, assignsFrom(source, "use"), assignsFrom(source, "new"))
	if !cfg.DisableBootstrap && (strings.Contains(rel, "Controller.lua") || strings.Contains(rel, "Service.lua")) {
		out += "\nreturn mod"
	}
	return out, fe
}

// rewriteMacros replaces `use "x"`, `use("x")`, `new "X"` and `new("X")` in
// code (not in strings or comments) with what they resolve to at runtime.
// Calls with anything but a plain string literal are left alone.
func rewriteMacros(src string, doUse, doNew bool) (string, fileEdits) {
	if !doUse && !doNew {
		return src, nil
	}
	var out strings.Builder
	fe := fileEdits{}
	line, lineStart, outLineStart := 1, 0, 0
	i := 0
	copyTo := func(end int) {
		for ; i < end && i < len(src); i++ {
			out.WriteByte(src[i])
			if src[i] == '\n' {
				line++
				lineStart = i + 1
				outLineStart = out.Len()
			}
		}
	}

	for i < len(src) {
		c := src[i]
		switch {
		case c == '-' && strings.HasPrefix(src[i:], "--"):
			if n := longBracketLen(src, i+2); n > 0 {
				copyTo(longBracketEnd(src, i+2, n))
			} else {
				end := strings.IndexByte(src[i:], '\n')
				if end < 0 {
					end = len(src) - i
				}
				copyTo(i + end)
			}
		case c == '[' && longBracketLen(src, i) > 0:
			copyTo(longBracketEnd(src, i, longBracketLen(src, i)))
		case c == '"' || c == '\'' || c == '`':
			copyTo(quotedEnd(src, i))
		case isIdentByte(c) && (c < '0' || c > '9'):
			start := i
			end := i
			for end < len(src) && isIdentByte(src[end]) {
				end++
			}
			word := src[start:end]
			if (word == "use" && doUse || word == "new" && doNew) && !afterIndexOp(src, start) {
				replace := func(repl string, oEnd int) {
					nStart := out.Len() - outLineStart
					out.WriteString(repl)
					fe[line] = append(fe[line], lineEdit{
						oStart: start - lineStart, oEnd: oEnd - lineStart,
						nStart: nStart, nEnd: out.Len() - outLineStart,
					})
					i = oEnd
				}
				if lit, content, callEnd, ok := stringCallArg(src, end); ok {
					if repl, ok := macroReplacement(word, lit, content); ok {
						replace(repl, callEnd)
						continue
					}
				} else if word == "use" && instanceCallArg(src, end) {
					// use(instance) is require(instance); the argument is
					// scanned as code next.
					replace("require", end)
					continue
				}
			}
			copyTo(end)
		default:
			copyTo(i + 1)
		}
	}
	if len(fe) == 0 {
		fe = nil
	}
	return out.String(), fe
}

// longBracketLen returns the length of a long bracket opening ([[, [==[) at
// i, or 0 if there is none.
func longBracketLen(src string, i int) int {
	if i >= len(src) || src[i] != '[' {
		return 0
	}
	j := i + 1
	for j < len(src) && src[j] == '=' {
		j++
	}
	if j < len(src) && src[j] == '[' {
		return j + 1 - i
	}
	return 0
}

// longBracketEnd returns the offset just past the long bracket opened at i.
func longBracketEnd(src string, i, n int) int {
	closer := "]" + strings.Repeat("=", n-2) + "]"
	k := strings.Index(src[i+n:], closer)
	if k < 0 {
		return len(src)
	}
	return i + n + k + len(closer)
}

// quotedEnd returns the offset just past the string starting at i. Quoted
// strings also end at a newline (a syntax error luau-lsp reports itself).
func quotedEnd(src string, i int) int {
	q := src[i]
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			j++
		case q:
			return j + 1
		case '\n':
			if q != '`' {
				return j
			}
		}
	}
	return len(src)
}

// afterIndexOp reports whether the word at i follows '.' or ':' (a field or
// method named use/new, not the macro).
func afterIndexOp(src string, i int) bool {
	k := i - 1
	for k >= 0 && (src[k] == ' ' || src[k] == '\t') {
		k--
	}
	return k >= 0 && (src[k] == '.' || src[k] == ':')
}

// stringCallArg matches ` "x"` or `("x")` after a macro name ending at i, on
// the same line. It returns the literal with its quotes, its content and the
// offset just past the call.
func stringCallArg(src string, i int) (lit, content string, end int, ok bool) {
	skip := func(j int) int {
		for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		return j
	}
	j := skip(i)
	paren := j < len(src) && src[j] == '('
	if paren {
		j = skip(j + 1)
	}
	if j >= len(src) || (src[j] != '"' && src[j] != '\'') {
		return "", "", 0, false
	}
	q := src[j]
	k := j + 1
	for k < len(src) && src[k] != q {
		if src[k] == '\\' || src[k] == '\n' || src[k] == '"' {
			return "", "", 0, false
		}
		k++
	}
	if k >= len(src) {
		return "", "", 0, false
	}
	content = src[j+1 : k]
	end = k + 1
	if paren {
		end = skip(end)
		if end >= len(src) || src[end] != ')' {
			return "", "", 0, false
		}
		end++
	}
	return `"` + content + `"`, content, end, true
}

// instanceCallArg reports whether the macro name ending at i is called as
// `(expr)` on one line, where expr looks like an instance: an index or method
// chain such as `script.Parent.X` or `shared:WaitForChild("X")`. A bare name
// or a string expression could be a path, which require() would report as an
// unknown require, so those stay `use` (typed any).
func instanceCallArg(src string, i int) bool {
	j := i
	for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
		j++
	}
	if j >= len(src) || src[j] != '(' {
		return false
	}
	depth, indexed := 0, false
	for k := j; k < len(src); k++ {
		switch c := src[k]; c {
		case '\n':
			return false
		case '"', '\'', '`':
			if k == j+1 {
				return false // a string argument
			}
			k = quotedEnd(src, k) - 1
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return indexed
			}
		case '.':
			if k+1 < len(src) && src[k+1] == '.' {
				return false // concatenation
			}
			indexed = true
		case ':':
			indexed = true
		}
	}
	return false
}

// macroReplacement mirrors templates/globals/use.luau and new.luau.
func macroReplacement(macro, lit, m string) (string, bool) {
	if macro == "new" {
		return "Instance.new(" + lit + ")", true
	}
	if m == "" {
		return "", false
	}
	switch {
	case m[0] == '.' || m[0] == '@':
		return "require(" + lit + ")", true
	case m[0] == '/':
		var b strings.Builder
		b.WriteString(`require(game:GetService("ReplicatedStorage")`)
		for seg := range strings.SplitSeq(m[1:], "/") {
			if seg == "" {
				return "", false
			}
			fmt.Fprintf(&b, `:WaitForChild("%s")`, seg)
		}
		b.WriteString(")")
		return b.String(), true
	case strings.ToLower(m) == m:
		return `require(game:GetService("ReplicatedStorage"):WaitForChild("packages"):WaitForChild(` + lit + `))`, true
	default:
		return "game:GetService(" + lit + ")", true
	}
}

// luauLspLine matches luau-lsp's plain formatter:
// `path[ [instance]]:line:col-endcol: (W0) Kind: message`.
var luauLspLine = regexp.MustCompile(`^(.+?):(\d+):(\d+)(?:-[\d:]+)?: \(\w+\) (\w+): (.*)$`)

// luauLspInstance is the instance path luau-lsp adds after a file path.
var luauLspInstance = regexp.MustCompile(` \[[^\]]*\]$`)

// parseLuauLspOutput reads luau-lsp's plain output from a run in shadow. It
// returns the diagnostics (paths relative to shadow, columns mapped back to
// the files) and any errors luau-lsp logged.
func parseLuauLspOutput(out, shadow string, edits map[string]fileEdits) ([]CheckDiagnostic, []string) {
	var diags []CheckDiagnostic
	var toolErrs []string
	// Messages can name other files by their path in the checked copy.
	stripShadow := func(s string) string {
		return strings.ReplaceAll(s, shadow+string(filepath.Separator), "")
	}
	inDiag := false
	for line := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if msg, ok := strings.CutPrefix(line, "[ERROR]"); ok {
			toolErrs = append(toolErrs, strings.TrimSpace(msg))
			inDiag = false
			continue
		}
		if strings.HasPrefix(line, "[INFO]") || strings.HasPrefix(line, "[WARN]") || strings.HasPrefix(line, "[DEBUG]") {
			inDiag = false
			continue
		}
		m := luauLspLine.FindStringSubmatch(line)
		if m == nil {
			// The rest of a multi-line message ("caused by: ...").
			if inDiag {
				diags[len(diags)-1].Message += "\n" + stripShadow(strings.TrimSpace(line))
			}
			continue
		}
		path := luauLspInstance.ReplaceAllString(m[1], "")
		if filepath.IsAbs(path) {
			rel, err := filepath.Rel(shadow, path)
			if err != nil || !isUnder(shadow, path) {
				inDiag = false
				continue // a package or definitions file
			}
			path = rel
		}
		path = filepath.ToSlash(path)
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		if fe := edits[path]; fe != nil {
			col = fe.originalColumn(ln, col)
		}
		// Rewriting use() into require() lets luau-lsp see require cycles
		// that ChainLink code avoids at runtime by requiring in init/start.
		if strings.HasPrefix(m[5], "Cyclic dependencies are only supported") {
			inDiag = false
			continue
		}
		sev := "warning"
		if m[4] == "TypeError" || m[4] == "SyntaxError" {
			sev = "error"
		}
		diags = append(diags, CheckDiagnostic{
			File: path, Line: ln, Column: col, Severity: sev, Code: m[4], Message: stripShadow(m[5]), Source: "luau-lsp",
		})
		inDiag = true
	}
	return diags, toolErrs
}

// ---------- selene ----------

// seleneLine matches selene's quiet display style:
// `path:line:col: severity[code]: message`.
var seleneLine = regexp.MustCompile(`^(.+?):(\d+):(\d+): (error|warning)\[(\w+)\]: (.*)$`)

// runSelene lints with selene when chain.toml lists it and the project has a
// selene.toml (whose std declares the ChainLink globals). It runs on the
// files themselves, which selene parses fine.
func runSelene(root string, cfg ProjectConfig, chain ChainLinkConfig, filters []string) ([]CheckDiagnostic, string, error) {
	spec, alias, ok := toolSpecFor(chain, "selene")
	if !ok {
		return nil, "", nil
	}
	if !fileExists(filepath.Join(root, "selene.toml")) {
		return nil, "selene: no selene.toml in the project", nil
	}
	targets := filters
	if len(targets) == 0 {
		for _, r := range cfg.Roots {
			if dirExists(filepath.Join(root, r.Dir)) {
				targets = append(targets, filepath.ToSlash(r.Dir))
			}
		}
	}
	if len(targets) == 0 {
		return nil, "", nil
	}
	bin, err := toolBinary(spec, alias)
	if err != nil {
		return nil, "", err
	}
	cmd := exec.Command(bin, append([]string{"--display-style=quiet", "--no-summary"}, targets...)...)
	cmd.Dir = root
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()

	diags := parseSeleneOutput(out.String())
	// selene exits 1 when it finds errors; anything else without output is a failure.
	if runErr != nil && len(diags) == 0 {
		return nil, "", fmt.Errorf("selene failed: %v\n%s", runErr, strings.TrimSpace(out.String()))
	}
	return dropGeneratedFiles(root, diags), "", nil
}

func parseSeleneOutput(out string) []CheckDiagnostic {
	var diags []CheckDiagnostic
	for line := range strings.SplitSeq(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		m := seleneLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		diags = append(diags, CheckDiagnostic{
			File: filepath.ToSlash(strings.TrimPrefix(m[1], "./")), Line: ln, Column: col,
			Severity: m[4], Code: m[5], Message: m[6], Source: "selene",
		})
	}
	return diags
}
