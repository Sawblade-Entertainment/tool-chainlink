package main

// Command wrappers: the flag parsing in front of commands whose work lives in
// a function taking plain values (handleBuild(path), handleRemove(name), ...).

import (
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func runInit(args []string) error {
	f := newFlags("init", "")
	if err := f.Parse(args); err != nil {
		return err
	}
	if err := f.NoArgs(); err != nil {
		return err
	}
	return handleInit()
}

func runRemove(args []string) error {
	f := newFlags("remove", "<name>")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return f.Usagef("expected the name of one tool or package, got %d arguments", f.NArg())
	}
	return handleRemove(f.Arg(0))
}

func runBuild(args []string) error {
	f := newFlags("build", "<output.rbxl|.rbxlx|.rbxm|.rbxmx>")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return f.Usagef("expected one output file, got %d arguments", f.NArg())
	}
	return handleBuild(f.Arg(0))
}

// runSourcemap is lenient about flags it doesn't know: luau-lsp's rojoPath
// integration calls `chainlink sourcemap --output <path>` along with flags and
// a project file that chainlink has no use for. Only -h and --json are read
// strictly.
func runSourcemap(args []string) error {
	f := newFlags("sourcemap", "[-o <file>]")
	const usage = "write the sourcemap to this file instead of stdout (luau-lsp passes it; other arguments from luau-lsp are ignored)"
	out := f.String("output", "", usage)
	f.StringVar(out, "o", "", usage)
	if slices.ContainsFunc(args, func(a string) bool { return a == "-h" || a == "-help" || a == "--help" }) {
		help := []string{"-h"}
		if wantsJSON(args) {
			help = append(help, "--json")
		}
		return f.Parse(help)
	}
	setJSONMode(wantsJSON(args))
	return handleSourcemap(sourcemapOutput(args))
}

// runExpand checks the arguments of `chainlink expand`; handleExpand does the
// work.
func runExpand(args []string) error {
	f := newFlags("expand", "<file> [--line <n>]")
	line := f.Int("line", 0, "map this line number from Studio (an error or stack frame) to the file's line, or name the injected code on it, instead of printing the script")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return f.Usagef("expected one script file, got %d arguments", f.NArg())
	}
	file := f.Arg(0)
	if ext := strings.ToLower(filepath.Ext(file)); ext != ".luau" && ext != ".lua" {
		return f.Usagef("%s is not a script: expand takes a .luau or .lua file", file)
	}
	lineSet := false
	f.Visit(func(fl *flag.Flag) { lineSet = lineSet || fl.Name == "line" })
	if lineSet && *line < 1 {
		return f.Usagef("--line takes a line number from Studio, 1 or more, got %d", *line)
	}
	return handleExpand(file, *line)
}

func runGlobal(args []string) error {
	f := newFlags("self-install", "")
	if err := f.Parse(args); err != nil {
		return err
	}
	if err := f.NoArgs(); err != nil {
		return err
	}
	return handleGlobal()
}

// versionResult is what `chainlink version --json` prints.
type versionResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

func runVersion(args []string) error {
	f := newFlags("version", "")
	if err := f.Parse(args); err != nil {
		return err
	}
	if err := f.NoArgs(); err != nil {
		return err
	}
	if jsonMode {
		return emitResult(versionResult{Name: "chainlink", Version: chainlinkVersion})
	}
	_, err := fmt.Fprintf(uiOut, "chainlink %s\n", chainlinkVersion)
	return err
}
