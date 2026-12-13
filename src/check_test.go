package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRewriteMacros(t *testing.T) {
	const rs = `game:GetService("ReplicatedStorage")`
	cases := []struct{ name, in, want string }{
		{"service", `local P = use "Players"`, `local P = game:GetService("Players")`},
		{"service parens", `local P = use("Players")`, `local P = game:GetService("Players")`},
		{"shared path", `local T = use "/shared/Types"`, `local T = require(` + rs + `:WaitForChild("shared"):WaitForChild("Types"))`},
		{"package", `local vide = use 'vide'`, `local vide = require(` + rs + `:WaitForChild("packages"):WaitForChild("vide"))`},
		{"relative", `local x = use "./x"`, `local x = require("./x")`},
		{"parent", `local x = use ( "../x" )`, `local x = require("../x")`},
		{"alias", `local x = use "@lib/x"`, `local x = require("@lib/x")`},
		{"new", `local p = new "Part"`, `local p = Instance.new("Part")`},
		{"new parens", `local p = new("Part")`, `local p = Instance.new("Part")`},
		{"two on a line", `local a, b = use "A", new "B"`, `local a, b = game:GetService("A"), Instance.new("B")`},
		{"in string", `local s = "use 'Players'"`, `local s = "use 'Players'"`},
		{"escaped quote in string", `local s = "a\" use 'P' \"" .. x`, `local s = "a\" use 'P' \"" .. x`},
		{"interpolated string", "local s = `use \"P\"`", "local s = `use \"P\"`"},
		{"line comment", `x = 1 -- use "Players"`, `x = 1 -- use "Players"`},
		{"long comment", "--[==[ use \"P\"\n]==] local P = use \"P\"", "--[==[ use \"P\"\n]==] local P = game:GetService(\"P\")"},
		{"long string", `local s = [[use "P"]]`, `local s = [[use "P"]]`},
		{"field", `local x = obj.use "P"`, `local x = obj.use "P"`},
		{"method", `local x = obj:new "P"`, `local x = obj:new "P"`},
		{"longer name", `local x = reuse "P"`, `local x = reuse "P"`},
		{"instance", `local x = use(script.Parent.X)`, `local x = require(script.Parent.X)`},
		{"instance method", `local W = use (shared:WaitForChild("W"))`, `local W = require (shared:WaitForChild("W"))`},
		{"bare name", `local x = use(name)`, `local x = use(name)`},
		{"concatenation", `local x = use(prefix .. "x")`, `local x = use(prefix .. "x")`},
		{"string expression", `local x = use("/a/" .. n.x)`, `local x = use("/a/" .. n.x)`},
		{"unclosed on the line", "local x = use(a.b,\nc)", "local x = use(a.b,\nc)"},
		{"on next line", "local x = use\n\"P\"", "local x = use\n\"P\""},
		{"empty path segment", `local x = use "/a//b"`, `local x = use "/a//b"`},
		{"escape in literal", `local x = use "a\nb"`, `local x = use "a\nb"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := rewriteMacros(c.in, true, true)
			if got != c.want {
				t.Errorf("rewriteMacros(%q)\n got %q\nwant %q", c.in, got, c.want)
			}
			if strings.Count(got, "\n") != strings.Count(c.in, "\n") {
				t.Errorf("line count changed: %q", got)
			}
		})
	}
}

func TestRewriteMacrosOnlyWhenEnabled(t *testing.T) {
	src := `local P = use "Players"; local p = new "Part"`
	if got, fe := rewriteMacros(src, false, false); got != src || fe != nil {
		t.Errorf("disabled: got %q, edits %v", got, fe)
	}
	got, _ := rewriteMacros(src, true, false)
	if want := `local P = game:GetService("Players"); local p = new "Part"`; got != want {
		t.Errorf("use only: got %q, want %q", got, want)
	}
}

func TestOriginalColumn(t *testing.T) {
	src := "-- header\nlocal P = use \"Players\"; local n: number = P"
	got, fe := rewriteMacros(src, true, false)
	lines := strings.Split(got, "\n")
	newCol := strings.Index(lines[1], "local n") + 1
	origCol := strings.Index(strings.Split(src, "\n")[1], "local n") + 1
	if c := fe.originalColumn(2, newCol); c != origCol {
		t.Errorf("after the edit: column %d maps to %d, want %d", newCol, c, origCol)
	}
	// Inside the replacement, the column is where the macro call starts.
	if c := fe.originalColumn(2, 15); c != 11 {
		t.Errorf("inside the edit: got %d, want 11", c)
	}
	if c := fe.originalColumn(2, 3); c != 3 {
		t.Errorf("before the edit: got %d, want 3", c)
	}
	if c := fe.originalColumn(1, 5); c != 5 {
		t.Errorf("line without edits: got %d, want 5", c)
	}
}

func TestCheckSourceAddsReturnMod(t *testing.T) {
	cfg := defaultConfig()
	src := "function mod:init() end"
	if got, _ := checkSource(cfg, src, "server/DataService.luau"); got != src+"\nreturn mod" {
		t.Errorf("service: got %q", got)
	}
	if got, _ := checkSource(cfg, src, "shared/Util.luau"); got != src {
		t.Errorf("plain module: got %q", got)
	}
	cfg.DisableBootstrap = true
	if got, _ := checkSource(cfg, src, "server/DataService.luau"); got != src {
		t.Errorf("bootstrap disabled: got %q", got)
	}
	// Macros are only rewritten when the build would inject them (assigned from).
	if got, _ := checkSource(defaultConfig(), `print(use "Players")`, "shared/x.luau"); got != `print(use "Players")` {
		t.Errorf("unassigned use: got %q", got)
	}
}

func TestParseLuauLspOutput(t *testing.T) {
	tmp := t.TempDir()
	shadow := filepath.Join(tmp, "project")
	// An absolute path outside the project on every OS ("/home/..." has no
	// drive letter, so it isn't absolute on Windows).
	pkgFile := filepath.Join(tmp, ".chainlink", "packages", "x", "src", "init.luau")
	edits := map[string]fileEdits{
		"client/A.luau": {3: {{oStart: 10, oEnd: 23, nStart: 10, nEnd: 36}}},
	}
	out := strings.Join([]string{
		"[INFO] Loading definitions file: @roblox - /x/globalTypes.d.luau",
		"[WARN] client does not allow didChangeWatchedFiles registration",
		filepath.Join(shadow, "client", "A.luau") + " [game/StarterPlayer/StarterPlayerScripts/A]:3:40-45: (W0) TypeError: Expected this to be",
		"\t'number'",
		"but got 'string'",
		"client/A.luau:3:7-7: (W0) LocalUnused: Variable 'x' is never used; prefix with '_' to silence",
		"shared/B.luau:1:1-0: (W0) SyntaxError: Expected identifier",
		"shared/C.luau:2:1-5: (W0) TypeError: Cyclic dependencies are only supported if all modules in the cycle use 'export' syntax. The following modules do not use 'export': " + filepath.Join(shadow, "shared", "D.luau"),
		"  more of the cycle message",
		"shared/C.luau:3:1-5: (W0) TypeError: Unknown require: " + filepath.Join(shadow, "shared", "E.luau"),
		pkgFile + " [game/ReplicatedStorage/packages/x]:1:1-2: (W0) TypeError: in a package",
		"  continuation of the package error",
		"[ERROR] Failed to load definitions file",
		"",
	}, "\n")
	diags, toolErrs := parseLuauLspOutput(out, shadow, edits)
	want := []CheckDiagnostic{
		{File: "client/A.luau", Line: 3, Column: 27, Severity: "error", Code: "TypeError", Message: "Expected this to be\n'number'\nbut got 'string'", Source: "luau-lsp"},
		{File: "client/A.luau", Line: 3, Column: 7, Severity: "warning", Code: "LocalUnused", Message: "Variable 'x' is never used; prefix with '_' to silence", Source: "luau-lsp"},
		{File: "shared/B.luau", Line: 1, Column: 1, Severity: "error", Code: "SyntaxError", Message: "Expected identifier", Source: "luau-lsp"},
		{File: "shared/C.luau", Line: 3, Column: 1, Severity: "error", Code: "TypeError", Message: "Unknown require: " + filepath.Join("shared", "E.luau"), Source: "luau-lsp"},
	}
	if !slices.Equal(diags, want) {
		t.Errorf("diagnostics:\n got %+v\nwant %+v", diags, want)
	}
	if !slices.Equal(toolErrs, []string{"Failed to load definitions file"}) {
		t.Errorf("tool errors: %v", toolErrs)
	}
}

func TestParseSeleneOutput(t *testing.T) {
	out := "client/a.luau:1:7: warning[unused_variable]: x is assigned a value, but never used\n" +
		"./server/b.luau:2:4: error[undefined_variable]: `a` is not defined\n" +
		"Results:\n1 errors\n"
	got := parseSeleneOutput(out)
	want := []CheckDiagnostic{
		{File: "client/a.luau", Line: 1, Column: 7, Severity: "warning", Code: "unused_variable", Message: "x is assigned a value, but never used", Source: "selene"},
		{File: "server/b.luau", Line: 2, Column: 4, Severity: "error", Code: "undefined_variable", Message: "`a` is not defined", Source: "selene"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestSortCheckDiagnosticsDedupes(t *testing.T) {
	d := func(f string, l, c int) CheckDiagnostic {
		return CheckDiagnostic{File: f, Line: l, Column: c, Message: "m"}
	}
	other := d("a", 1, 5)
	other.Message = "other"
	got := sortCheckDiagnostics([]CheckDiagnostic{d("b", 1, 1), d("a", 2, 1), d("a", 1, 5), other, d("a", 1, 2), d("a", 1, 5)})
	want := []CheckDiagnostic{d("a", 1, 2), d("a", 1, 5), other, d("a", 2, 1), d("b", 1, 1)}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestMatchesFilters(t *testing.T) {
	cases := []struct {
		rel     string
		filters []string
		want    bool
	}{
		{"client/A.luau", nil, true},
		{"client/A.luau", []string{"client"}, true},
		{"client/A.luau", []string{"client/A.luau"}, true},
		{"clientx/A.luau", []string{"client"}, false},
		{"server/B.luau", []string{"client", "shared"}, false},
		{"server/B.luau", []string{"."}, true},
	}
	for _, c := range cases {
		if got := matchesFilters(c.rel, c.filters); got != c.want {
			t.Errorf("matchesFilters(%q, %v) = %v", c.rel, c.filters, got)
		}
	}
}

func TestCheckFilters(t *testing.T) {
	root := cliChdirTemp(t)
	writeTestFile(t, filepath.Join(root, "client", "A.luau"), "")
	got, err := checkFilters(root, []string{"client", "./client/A.luau", "."})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"client", "client/A.luau", "."}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if _, err := checkFilters(root, []string{"missing"}); err == nil {
		t.Error("a missing path should fail")
	}
	if _, err := checkFilters(root, []string{".."}); err == nil {
		t.Error("a path outside the project should fail")
	}
}

func TestWriteCheckShadow(t *testing.T) {
	buildHermeticHome(t)
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "chain.toml"), "")
	writeTestFile(t, filepath.Join(root, "client", "PetController.luau"), "local T = use \"/shared/Types\"\nfunction mod:init() end")
	writeTestFile(t, filepath.Join(root, "server", "Main.server.luau"), "print(1)")
	writeTestFile(t, filepath.Join(root, "shared", "Types.luau"), "export type X = number\nreturn {}")
	writeTestFile(t, filepath.Join(root, "client", "connection", "Net.luau"),
		"--!strict\n--!native\n-- File generated by Blink v0.18.9 (https://github.com/1Axen/Blink)\nreturn {}")
	writeTestFile(t, filepath.Join(root, "shared", "Data.json"), `{"a": 1}`)
	writeTestFile(t, filepath.Join(root, "shared", "lib", ".luaurc"), `{"aliases": {}}`)
	writeTestFile(t, filepath.Join(root, ".luaurc"), `{"languageMode": "nonstrict"}`)
	writeTestFile(t, filepath.Join(root, ".vscode", "globals.d.luau"), "declare mod: any")

	cfg := defaultConfig()
	shadow := filepath.Join(t.TempDir(), "project")
	sm := buildSourcemap(cfg, root)
	files, edits, err := writeCheckShadow(root, shadow, cfg, sm, []string{"client", "shared"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"client/PetController.luau", "shared/Types.luau"}; !slices.Equal(files, want) {
		t.Errorf("files to analyze: got %v, want %v", files, want)
	}
	if edits["client/PetController.luau"] == nil || len(edits) != 1 {
		t.Errorf("edits: %v", edits)
	}

	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(shadow, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	wantCtrl := "local T = require(game:GetService(\"ReplicatedStorage\"):WaitForChild(\"shared\"):WaitForChild(\"Types\"))\nfunction mod:init() end\nreturn mod"
	if got := read("client/PetController.luau"); got != wantCtrl {
		t.Errorf("controller copy:\n got %q\nwant %q", got, wantCtrl)
	}
	// Files outside the filters, and generated ones, are still copied, so requires resolve.
	if got := read("server/Main.server.luau"); got != "print(1)" {
		t.Errorf("server script copy: %q", got)
	}
	read("client/connection/Net.luau")
	for _, rel := range []string{"shared/Data.json", "shared/lib/.luaurc", ".luaurc", ".vscode/globals.d.luau"} {
		read(rel)
	}
}

func TestDropGeneratedFiles(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "client", "Net.luau"), "--!strict\n-- File generated by Blink v0.18.9\nreturn {}")
	writeTestFile(t, filepath.Join(root, "client", "B.luau"), "-- B's sound files are generated by tools/gen_sounds.py\nreturn {}")
	diags := []CheckDiagnostic{{File: "client/Net.luau"}, {File: "client/B.luau"}, {File: "client/Net.luau"}}
	var got []string
	for _, d := range dropGeneratedFiles(root, diags) {
		got = append(got, d.File)
	}
	if want := []string{"client/B.luau"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPrintCheckCountsFailedFiles(t *testing.T) {
	var b strings.Builder
	printCheck(&b, CheckResult{Files: 5, Errors: 3, Warnings: 1, Diagnostics: []CheckDiagnostic{
		{File: "a.luau", Severity: "error"}, {File: "a.luau", Severity: "error"},
		{File: "b.luau", Severity: "error"}, {File: "c.luau", Severity: "warning"},
	}})
	if !strings.Contains(b.String(), "Failed 2 of 5 file(s): 3 error(s), 1 warning(s)") {
		t.Errorf("summary: %q", b.String())
	}
}

func TestRobloxTypeDefinitions(t *testing.T) {
	home := buildHermeticHome(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte("declare game: DataModel"))
	}))
	old := robloxTypesURL
	robloxTypesURL = srv.URL
	t.Cleanup(func() { robloxTypesURL = old })

	p, err := robloxTypeDefinitions(home)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(p); string(data) != "declare game: DataModel" || hits != 1 {
		t.Fatalf("first call: %q, %d requests", data, hits)
	}
	if _, err := robloxTypeDefinitions(home); err != nil || hits != 1 {
		t.Fatalf("a fresh copy should be reused: err %v, %d requests", err, hits)
	}

	// A stale copy is refreshed, and kept when the refresh fails.
	stale := time.Now().Add(-robloxTypesMaxAge - time.Hour)
	os.Chtimes(p, stale, stale)
	if _, err := robloxTypeDefinitions(home); err != nil || hits != 2 {
		t.Fatalf("a stale copy should be refreshed: err %v, %d requests", err, hits)
	}
	os.Chtimes(p, stale, stale)
	srv.Close()
	if got, err := robloxTypeDefinitions(home); err != nil || got != p {
		t.Fatalf("a failed refresh should keep the old copy: %q, %v", got, err)
	}

	// With no copy at all, a failed download is an error.
	os.Remove(p)
	if _, err := robloxTypeDefinitions(home); err == nil {
		t.Fatal("expected an error without a cached copy")
	}
}

func TestCheckSettings(t *testing.T) {
	root := t.TempDir()
	if got := string(checkSettings(root)); got != "{}" {
		t.Errorf("no project settings: %s", got)
	}
	project := `{"luau-lsp.fflags.enableNewSolver": true}`
	writeTestFile(t, filepath.Join(root, ".vscode", "settings.json"), project)
	if got := string(checkSettings(root)); got != project {
		t.Errorf("project settings: %s", got)
	}
	writeTestFile(t, filepath.Join(root, ".vscode", "settings.json"), "{ // a comment\n}")
	if got := string(checkSettings(root)); got != "{}" {
		t.Errorf("unparsable settings should be ignored: %s", got)
	}
}

// A project without .vscode/globals.d.luau is checked with the built-in globals.
func TestProjectGlobalsFallback(t *testing.T) {
	data, err := projectGlobals(t.TempDir())
	if err != nil || !strings.Contains(string(data), "declare asset: (path: string) -> string") {
		t.Errorf("projectGlobals = %q, %v", data, err)
	}
}
