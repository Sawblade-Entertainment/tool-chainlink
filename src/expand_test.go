package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// expandFiles are scripts of every kind the docs describe, by project path.
var expandFiles = map[string]string{
	"server/DataService.luau":     "local Players = use \"Players\"\nlocal part = new \"Part\"\nlocal icon = asset \"ui/icon.png\"\n\nfunction mod:start()\n\tprint(Players, part, icon)\nend\n",
	"server/Main.server.luau":     "print('hi')\n",
	"client/InputController.luau": "function mod:start() end",
	"client/Hud.client.luau":      "local gui = new \"ScreenGui\"\nprint(gui)\n",
	"first/Loading.client.luau":   "print('loading')\n",
	"shared/Util.luau":            "return 1",
	"shared/Legacy.lua":           "return 3\n",
	"shared/Empty.luau":           "",
	"shared/CRLF.luau":            "local a = 1\r\nreturn a\r\n",
	"shared/Paren.luau":           "(function() end)()\nreturn nil\n",
	"shared/Strict.luau":          "--!strict\nreturn 1\n",
	"shared/StrictUse.luau":       "--!strict\nlocal Players = use \"Players\"\nreturn Players\n",
	"shared/StrictService.luau":   "--!strict\nfunction mod.f() end\n",
	"shared/lib/init.luau":        "return {}\n",
	"src/init.luau":               "local Thing = use \"./Thing\"\nreturn Thing\n",
	"src/Thing.luau":              "return {}\n",
}

// expandPackageFiles are the scripts of an installed package, by path under
// its folder in ~/.chainlink/packages.
var expandPackageFiles = map[string]string{
	"src/init.luau":          "return {}\n",
	"src/HelperService.luau": "local Players = use \"Players\"\nreturn Players\n",
}

// expandProject writes expandFiles and an installed package into a scratch
// project with the given chain.toml settings, and returns a Server over it:
// the one that would sync it.
func expandProject(t *testing.T, tomlHead string) *Server {
	t.Helper()
	cliProject(t)
	s := serveNewServer(t, ProjectConfig{}) // also moves the home, so write the package after it
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for rel, src := range expandFiles {
		serveWriteFile(t, root, rel, src)
	}
	for rel, src := range expandPackageFiles {
		serveWriteFile(t, packagesBase(), "scope_pkg/1.0.0/"+rel, src)
	}
	serveWriteFile(t, root, chainTomlName, tomlHead+"\n[Package]\nName = \"mylib\"\n\n[Packages]\npkg = \"scope/pkg@1.0.0\"\n")
	s.root = root
	s.cfg = loadConfig()
	s.active = presentPackages(s.cfg)
	return s
}

// expandText runs `chainlink expand args...` in text mode and returns what it
// printed to stdout.
func expandText(t *testing.T, args ...string) (code int, stdout string) {
	t.Helper()
	var out bytes.Buffer
	old := expandOut
	expandOut = &out
	defer func() { expandOut = old }()
	code, _, _ = runCLI(t, append([]string{"expand"}, args...)...)
	return code, out.String()
}

// expandJSON runs `chainlink expand args... --json` and decodes the result.
func expandJSON(t *testing.T, args ...string) expandResult {
	t.Helper()
	code, out, errOut := runCLI(t, append([]string{"expand", "--json"}, args...)...)
	if code != exitOK {
		t.Fatalf("expand %v: code %d, stderr %s", args, code, errOut)
	}
	var res expandResult
	oneJSONLine(t, out, &res)
	return res
}

// The point of the command: what expand prints for a file is, byte for byte,
// the Source serve syncs for it and build writes into a place, with and
// without the bootstrap.
func TestExpandPrintsWhatServeAndBuildSend(t *testing.T) {
	for _, tc := range []struct{ name, toml string }{
		{"bootstrap", ""},
		{"DisableBootstrap", "DisableBootstrap = true\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := expandProject(t, tc.toml)

			b := NewBuilder(s.cfg, s.root)
			b.populatePlace()
			built := map[string]string{}
			for _, top := range b.top {
				walk(top, func(inst *Instance) {
					if inst.FilePath != "" && isScriptClass(inst.Class) {
						built[inst.FilePath] = buildSource(t, inst)
					}
				})
			}

			var project, pkg []string
			for _, ev := range s.snapshot() {
				lower := strings.ToLower(ev.Path)
				if strings.HasPrefix(ev.Path, "bootstrap/") || !(strings.HasSuffix(lower, ".luau") || strings.HasSuffix(lower, ".lua")) {
					continue
				}
				arg := ev.Path // as an agent would pass it: relative to the project
				if strings.HasPrefix(ev.Path, pkgPrefix) {
					arg = s.absPath(ev.Path)
					pkg = append(pkg, strings.TrimPrefix(ev.Path, pkgPrefix+"scope_pkg/1.0.0/"))
				} else {
					project = append(project, ev.Path)
				}
				// arg is also how build names the file it wrote.
				if got, ok := built[arg]; !ok || got != ev.Source {
					t.Errorf("%s: build wrote\n%q\nserve syncs\n%q", ev.Path, got, ev.Source)
				}

				res := expandJSON(t, arg)
				if res.Source != ev.Source {
					t.Errorf("%s: expand --json source\n%q\nserve syncs\n%q", ev.Path, res.Source, ev.Source)
				}
				if want := ev.Target + "." + strings.Join(ev.InstancePath, "."); res.Instance != want || res.Class != ev.ClassName {
					t.Errorf("%s: expand says %s (%s), serve syncs %s (%s)", ev.Path, res.Instance, res.Class, want, ev.ClassName)
				}
				if code, text := expandText(t, arg); code != exitOK || text != ev.Source {
					t.Errorf("%s: expand printed (code %d)\n%q\nserve syncs\n%q", ev.Path, code, text, ev.Source)
				}
			}

			// Every script was compared, so the loop above can't pass by
			// finding nothing.
			slices.Sort(project)
			slices.Sort(pkg)
			if want := sortedKeys(expandFiles); !slices.Equal(project, want) {
				t.Errorf("compared project files %v, want %v", project, want)
			}
			if want := sortedKeys(expandPackageFiles); !slices.Equal(pkg, want) {
				t.Errorf("compared package files %v, want %v", pkg, want)
			}
		})
	}
}

// Every line of every expanded script maps to the file line that holds the
// same text, or is named as the injected line it is.
func TestExpandMapsEveryStudioLine(t *testing.T) {
	for _, cfg := range []ProjectConfig{{}, {DisableBootstrap: true}} {
		for rel, src := range expandFiles {
			e := expandScript(cfg, src, rel)
			fileLines := strings.Split(src, "\n")
			studio := strings.Split(e.Source, "\n")
			seen := map[int]bool{}
			for n := 1; n <= len(studio); n++ {
				l, ok := e.studioLine(n, len(fileLines))
				if !ok {
					t.Fatalf("%s: no answer for line %d of %d", rel, n, len(studio))
				}
				text := strings.TrimSuffix(studio[n-1], "\r")
				if l.Studio != n || l.Text != text {
					t.Errorf("%s line %d: %+v", rel, n, l)
				}
				switch l.Kind {
				case lineHeader:
					if n > 3 || !strings.HasPrefix(text, "--!") || e.Offset != 3 {
						t.Errorf("%s line %d is not a header line: %q (offset %d)", rel, n, text, e.Offset)
					}
				case lineModWrapper:
					if !e.Wrapped || n != len(studio) || text != "return mod" {
						t.Errorf("%s line %d is not the wrapper's return: %q", rel, n, text)
					}
				case lineSource:
					seen[l.FileLine] = true
					if l.FileLine != n-e.Offset {
						t.Errorf("%s line %d: file line %d with offset %d", rel, n, l.FileLine, e.Offset)
					}
					want := strings.TrimSuffix(fileLines[l.FileLine-1], "\r")
					injected := l.FileLine == 1 && (len(e.Macros) > 0 || e.Wrapped)
					if injected != (len(l.Injected) > 0) {
						t.Errorf("%s line %d: injected = %v with macros %v, wrapped %v", rel, n, l.Injected, e.Macros, e.Wrapped)
					}
					if injected {
						// Injected code comes first on the line, the file's own after it.
						if !strings.HasSuffix(text, want) || text == want {
							t.Errorf("%s line %d = %q, want injected code then %q", rel, n, text, want)
						}
					} else if text != want {
						t.Errorf("%s line %d = %q, but file line %d is %q", rel, n, text, l.FileLine, want)
					}
				default:
					t.Errorf("%s line %d: kind %q", rel, n, l.Kind)
				}
			}
			if len(seen) != len(fileLines) {
				t.Errorf("%s: %d of the file's %d lines are in Studio", rel, len(seen), len(fileLines))
			}
			if _, ok := e.studioLine(len(studio)+1, len(fileLines)); ok {
				t.Errorf("%s: a line past the end was mapped", rel)
			}
			if _, ok := e.studioLine(0, len(fileLines)); ok {
				t.Errorf("%s: line 0 was mapped", rel)
			}
		}
	}
}

func TestExpandResult(t *testing.T) {
	s := expandProject(t, "")

	res := expandJSON(t, "server/DataService.luau")
	if res.File != "server/DataService.luau" || res.Instance != "ServerScriptService.init.DataService" || res.Class != "ModuleScript" {
		t.Errorf("service: %+v", res)
	}
	if res.Offset != 3 || !slices.Equal(res.Macros, []string{"use", "new", "asset"}) || !res.Wrapped || res.Lines != strings.Count(res.Source, "\n")+1 || res.Line != nil {
		t.Errorf("service: offset %d, macros %v, wrapped %v, lines %d, line %+v", res.Offset, res.Macros, res.Wrapped, res.Lines, res.Line)
	}

	// A file that starts with --!strict and has nothing injected is sent as it
	// is: no header, no offset.
	code, out, _ := runCLI(t, "expand", "shared/Strict.luau", "--json")
	if code != exitOK || !strings.Contains(out, `"offset":0,"macros":[],"wrapped":false`) {
		t.Errorf("--!strict file: code %d, %s", code, out)
	}
	if res = expandJSON(t, "shared/Strict.luau"); res.Source != expandFiles["shared/Strict.luau"] {
		t.Errorf("--!strict file changed: %q", res.Source)
	}
	// ...but its own --!strict doesn't stop the header when something is injected.
	if res = expandJSON(t, "shared/StrictUse.luau"); res.Offset != 3 || !slices.Equal(res.Macros, []string{"use"}) || res.Wrapped {
		t.Errorf("--!strict file with a macro: %+v", res)
	}
	if res = expandJSON(t, "shared/StrictService.luau"); res.Offset != 3 || len(res.Macros) != 0 || !res.Wrapped {
		t.Errorf("--!strict service: %+v", res)
	}
	if res = expandJSON(t, "shared/Util.luau"); res.Offset != 3 || len(res.Macros) != 0 || res.Wrapped || res.Instance != "ReplicatedStorage.shared.Util" {
		t.Errorf("plain module: %+v", res)
	}
	if res = expandJSON(t, "client/Hud.client.luau"); res.Class != "LocalScript" || res.Instance != "StarterPlayer.StarterPlayerScripts.init.Hud" || !slices.Equal(res.Macros, []string{"new"}) {
		t.Errorf("client script: %+v", res)
	}
	// An absolute path names the same file.
	abs := filepath.Join(s.root, "shared", "Util.luau")
	if res = expandJSON(t, abs); res.File != "shared/Util.luau" {
		t.Errorf("absolute path: file = %q", res.File)
	}
	// An installed package's file goes by its absolute path, as in the sourcemap.
	pkgFile := filepath.Join(packagesBase(), "scope_pkg", "1.0.0", "src", "HelperService.luau")
	if res = expandJSON(t, pkgFile); res.File != pkgFile || res.Instance != "ReplicatedStorage.packages.pkg.HelperService" {
		t.Errorf("package file: %+v", res)
	}
	// Nothing is added to it, though it is named like a Service and uses a macro.
	if res.Source != expandPackageFiles["src/HelperService.luau"] || res.Offset != 0 || len(res.Macros) != 0 || res.Wrapped {
		t.Errorf("package file changed: %+v", res)
	}
	if sum := res.summary(); !strings.Contains(sum, "installed package") {
		t.Errorf("package file summary = %q", sum)
	}
}

// DisableBootstrap = true turns off the mod wrapper (and the init scripts the
// roots sit under), not the header or the macros.
func TestExpandWithBootstrapDisabled(t *testing.T) {
	expandProject(t, "DisableBootstrap = true\n")

	res := expandJSON(t, "server/DataService.luau")
	if res.Wrapped || res.Offset != 3 || !slices.Equal(res.Macros, []string{"use", "new", "asset"}) || res.Instance != "ServerScriptService.DataService" {
		t.Errorf("service: %+v", res)
	}
	if strings.Contains(res.Source, "local mod = {}") || strings.Contains(res.Source, "return mod") {
		t.Errorf("service wrapped with the bootstrap disabled:\n%s", res.Source)
	}
	// With no wrapper, nothing is injected into this one, so its own
	// --!strict stands.
	if res = expandJSON(t, "shared/StrictService.luau"); res.Offset != 0 || res.Wrapped || res.Source != expandFiles["shared/StrictService.luau"] {
		t.Errorf("--!strict service: %+v", res)
	}
}

func TestExpandLine(t *testing.T) {
	expandProject(t, "")
	const file = "server/DataService.luau"

	line := func(n string, more ...string) expandLine {
		t.Helper()
		res := expandJSON(t, append([]string{file, "--line", n}, more...)...)
		if res.Line == nil || res.Source == "" {
			t.Fatalf("--line %s: %+v", n, res)
		}
		return *res.Line
	}

	// Studio lines 1-3 are the header.
	if l := line("2"); l.Kind != lineHeader || l.FileLine != 0 || l.Location != "" || l.Text != "--!native" {
		t.Errorf("line 2: %+v", l)
	}
	// Line 4 is the file's first line, behind the macro helpers and the wrapper.
	if l := line("4"); l.Kind != lineSource || l.FileLine != 1 || l.Location != file+":1" || !slices.Equal(l.Injected, []string{lineMacro, lineModWrapper}) {
		t.Errorf("line 4: %+v", l)
	}
	// The rest is the N-3 rule.
	if l := line("8"); l.Kind != lineSource || l.FileLine != 5 || l.Location != file+":5" || l.Injected != nil || l.Text != "function mod:start()" {
		t.Errorf("line 8: %+v", l)
	}
	// The file has 8 lines (the last one empty), so `return mod` is Studio line 12.
	if l := line("11"); l.Kind != lineSource || l.FileLine != 8 || l.Text != "" {
		t.Errorf("line 11: %+v", l)
	}
	if l := line("12"); l.Kind != lineModWrapper || l.FileLine != 0 || l.Text != "return mod" {
		t.Errorf("line 12: %+v", l)
	}

	// Text mode prints the answer alone: file:line, or what the injected line is.
	for n, want := range map[string]string{
		"8":  file + ":5\n",
		"4":  file + ":1\n",
		"1":  "header: Studio line 1 (--!strict) is one of the 3 lines ChainLink adds above " + file + "\n",
		"12": "mod wrapper: Studio line 12 (return mod) is added by ChainLink after the last line of " + file + "\n",
	} {
		if code, out := expandText(t, file, "--line", n); code != exitOK || out != want {
			t.Errorf("--line %s: code %d, printed %q, want %q", n, code, out, want)
		}
	}
	// With nothing added, the line is the file's own.
	if code, out := expandText(t, "--line=2", "shared/Strict.luau"); code != exitOK || out != "shared/Strict.luau:2\n" {
		t.Errorf("--!strict file: code %d, %q", code, out)
	}

	// A line the script doesn't have is a failure, not a guess.
	code, out, errOut := runCLI(t, "expand", file, "--line", "13", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitFailure || out != "" || !strings.Contains(e.Error, "has 12 lines in Studio") || e.Usage != "" {
		t.Errorf("--line 13: code %d, stdout %q, error %+v", code, out, e)
	}
}

func TestExpandErrors(t *testing.T) {
	expandProject(t, "")
	serveWriteFile(t, ".", "tools/gen.luau", "print(1)\n")
	serveWriteFile(t, ".", "server/init.server.luau", "print(1)\n")
	serveWriteFile(t, ".", "shared/init.luau", "return 1\n")
	serveWriteFile(t, ".", "shared/data.json", "{}\n")
	serveWriteFile(t, ".", "shared/notes.txt", "hi\n")

	for _, tc := range []struct {
		args []string
		code int
		want string // in the error
	}{
		// Bad usage: not one script file, or not a line number.
		{[]string{}, exitUsage, "expected one script file"},
		{[]string{"shared/Util.luau", "shared/Strict.luau"}, exitUsage, "expected one script file"},
		{[]string{"shared/data.json"}, exitUsage, "shared/data.json is not a script"},
		{[]string{"shared/notes.txt"}, exitUsage, "is not a script"},
		{[]string{"shared"}, exitUsage, "is not a script"},
		{[]string{"shared/Util.luau", "--line", "0"}, exitUsage, "--line takes a line number"},
		{[]string{"shared/Util.luau", "--line", "-2"}, exitUsage, "--line takes a line number"},
		{[]string{"shared/Util.luau", "--line", "four"}, exitUsage, "four"},
		{[]string{"shared/Util.luau", "--bogus"}, exitUsage, "bogus"},
		// Failures: there is no such script in Studio.
		{[]string{"shared/Missing.luau"}, exitFailure, "Missing.luau"},
		{[]string{"tools/gen.luau"}, exitFailure, "tools/gen.luau is not in a synced folder (client/, server/, shared/, first/, scene/, prefab/, src/)"},
		{[]string{filepath.Join(os.Getenv("HOME"), "elsewhere.luau")}, exitFailure, "is not in a synced folder"},
		{[]string{"server/init.server.luau"}, exitFailure, "server/init.server.luau is not synced: the init script of server/ is ChainLink's embedded bootstrap"},
		{[]string{"shared/init.luau"}, exitFailure, "shared/init.luau is not synced: an init file at the top of shared/"},
	} {
		if len(tc.args) > 0 && strings.Contains(tc.args[0], "elsewhere") {
			serveWriteFile(t, filepath.Dir(tc.args[0]), filepath.Base(tc.args[0]), "print(1)\n")
		}
		code, out, errOut := runCLI(t, append([]string{"expand", "--json"}, tc.args...)...)
		var e jsonError
		oneJSONLine(t, errOut, &e)
		if code != tc.code || out != "" || !strings.Contains(e.Error, tc.want) {
			t.Errorf("expand %v: code %d (want %d), stdout %q, error %q (want %q in it)", tc.args, code, tc.code, out, e.Error, tc.want)
		}
		if (e.Usage != "") != (tc.code == exitUsage) || (e.Usage != "" && !strings.HasPrefix(e.Usage, "chainlink expand <file>")) {
			t.Errorf("expand %v: usage = %q", tc.args, e.Usage)
		}
	}

	// From a folder that isn't the project, the error says where to run it.
	t.Chdir("shared")
	code, _, errOut := runCLI(t, "expand", "Util.luau", "--json")
	if code != exitFailure || !strings.Contains(errOut, "run chainlink expand in the project folder") {
		t.Errorf("outside the project folder: code %d, %s", code, errOut)
	}
}
