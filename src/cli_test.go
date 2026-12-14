package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// runCLI runs `chainlink args...` in a scratch home and project folder, and
// returns the exit code with what went to stdout (the JSON result) and to
// stderr (the JSON error). Status lines go to the real stderr and are not
// captured.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	oldOut, oldErr := jsonOut, cliErr
	jsonOut, cliErr = &out, &errb
	t.Cleanup(func() {
		jsonOut, cliErr = oldOut, oldErr
		setJSONMode(false)
	})
	code = run(args)
	return code, out.String(), errb.String()
}

// cliProject is an empty folder with its own home, so commands can't touch
// the real ones, that the test runs in.
func cliProject(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	dir := t.TempDir()
	t.Chdir(dir)
	return dir
}

// oneJSONLine checks that out is exactly one line of JSON and decodes it
// into v.
func oneJSONLine(t *testing.T, out string, v any) {
	t.Helper()
	line := strings.TrimSuffix(out, "\n")
	if line == "" || strings.Contains(line, "\n") {
		t.Fatalf("stdout is not exactly one line: %q", out)
	}
	if err := json.Unmarshal([]byte(line), v); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
}

type jsonError struct {
	Error string `json:"error"`
	Usage string `json:"usage"`
}

func TestEveryCommandDescribesItself(t *testing.T) {
	for _, c := range commands() {
		h := describeCommand(c)
		if h.Name != c.name {
			t.Errorf("%s: described as %q", c.name, h.Name)
		}
		if !strings.HasPrefix(h.Usage, "chainlink "+c.name) {
			t.Errorf("%s: usage = %q", c.name, h.Usage)
		}
		if h.Summary == "" {
			t.Errorf("%s: no summary", c.name)
		}
		for _, f := range h.Flags {
			if f.Name == "" || f.Type == "" || f.Usage == "" {
				t.Errorf("%s: incomplete flag %+v", c.name, f)
			}
			if f.Name == "json" || f.Name == "h" || f.Name == "help" {
				t.Errorf("%s: common flag %q listed under the command", c.name, f.Name)
			}
		}
	}
}

func TestEveryCommandAnswersHelpAsJSON(t *testing.T) {
	cliProject(t)
	for _, name := range commandNames() {
		code, out, errOut := runCLI(t, name, "-h", "--json")
		if code != exitOK || errOut != "" {
			t.Errorf("%s -h --json: code %d, stderr %q", name, code, errOut)
			continue
		}
		var h commandHelp
		oneJSONLine(t, out, &h)
		if h.Name != name {
			t.Errorf("%s -h --json described %q", name, h.Name)
		}
	}
	// Nothing was created or touched by asking for help.
	if entries, _ := os.ReadDir("."); len(entries) != 0 {
		t.Errorf("-h left files behind: %v", entries)
	}
}

func TestHelpJSONDescribesTheSuite(t *testing.T) {
	code, out, _ := runCLI(t, "help", "--json")
	if code != exitOK {
		t.Fatalf("code = %d", code)
	}
	var h suiteHelp
	oneJSONLine(t, out, &h)
	if h.Name != "chainlink" || h.Usage == "" || len(h.ExitCodes) != 3 {
		t.Errorf("suite help = %+v", h)
	}
	var names []string
	byName := map[string]commandHelp{}
	for _, c := range h.Commands {
		names = append(names, c.Name)
		byName[c.Name] = c
	}
	slices.Sort(names)
	if !slices.Equal(names, commandNames()) {
		t.Errorf("commands = %v, want %v", names, commandNames())
	}
	if len(h.CommonFlags) == 0 || h.CommonFlags[len(h.CommonFlags)-1].Name != "json" {
		t.Errorf("common flags = %+v", h.CommonFlags)
	}

	hasFlag := func(cmd, flag string) flagHelp {
		t.Helper()
		for _, f := range byName[cmd].Flags {
			if f.Name == flag {
				return f
			}
		}
		t.Errorf("%s has no --%s flag: %+v", cmd, flag, byName[cmd].Flags)
		return flagHelp{}
	}
	if f := hasFlag("install", "dry-run"); f.Type != "bool" {
		t.Errorf("install --dry-run = %+v", f)
	}
	if f := hasFlag("serve", "port"); f.Type != "int" || !slices.Equal(f.Aliases, []string{"p"}) {
		t.Errorf("serve --port = %+v (aliases should hold -p, and -p should not be listed twice)", f)
	}
	if f := hasFlag("status", "timeout"); f.Default != "30s" {
		t.Errorf("status --timeout = %+v", f)
	}
	hasFlag("publish-place", "draft")
}

func TestHelpForOneCommand(t *testing.T) {
	code, out, _ := runCLI(t, "help", "assets", "--json")
	var h commandHelp
	oneJSONLine(t, out, &h)
	if code != exitOK || h.Name != "assets" || len(h.Flags) == 0 {
		t.Errorf("code %d, help %+v", code, h)
	}

	code, _, errOut := runCLI(t, "help", "nope", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitUsage || !strings.Contains(e.Error, `unknown command "nope"`) {
		t.Errorf("code %d, error %+v", code, e)
	}
}

func TestBareJSONFlagIsSuiteHelp(t *testing.T) {
	code, out, _ := runCLI(t, "--json")
	var h suiteHelp
	oneJSONLine(t, out, &h)
	if code != exitOK || len(h.Commands) == 0 {
		t.Errorf("code %d, %d commands", code, len(h.Commands))
	}
}

func TestUsageListMatchesCommands(t *testing.T) {
	var listed []string
	for _, c := range usageCommands {
		listed = append(listed, strings.Fields(c[0])[0])
	}
	slices.Sort(listed)
	if !slices.Equal(listed, commandNames()) {
		t.Errorf("`chainlink help` lists %v, but the commands are %v", listed, commandNames())
	}
}

func TestUnknownCommandIsUsageError(t *testing.T) {
	code, out, errOut := runCLI(t, "frobnicate", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitUsage || out != "" {
		t.Errorf("code %d, stdout %q", code, out)
	}
	if !strings.Contains(e.Error, `"frobnicate"`) || !strings.Contains(e.Error, "install") || e.Usage == "" {
		t.Errorf("error should name the command and list the real ones: %+v", e)
	}
}

func TestBadFlagIsUsageErrorWithUsage(t *testing.T) {
	cliProject(t)
	code, out, errOut := runCLI(t, "status", "--bogus", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitUsage || out != "" {
		t.Errorf("code %d, stdout %q", code, out)
	}
	if !strings.Contains(e.Error, "bogus") || !strings.HasPrefix(e.Usage, "chainlink status") {
		t.Errorf("error = %+v", e)
	}
}

func TestMissingArgumentIsUsageError(t *testing.T) {
	cliProject(t)
	for _, args := range [][]string{{"add"}, {"remove"}, {"build"}, {"add", "a/b@1", "c/d@2"}} {
		code, _, errOut := runCLI(t, append(args, "--json")...)
		var e jsonError
		oneJSONLine(t, errOut, &e)
		if code != exitUsage || e.Usage == "" {
			t.Errorf("%v: code %d, error %+v", args, code, e)
		}
	}
}

func TestTextErrorsStayText(t *testing.T) {
	cliProject(t)
	code, out, errOut := runCLI(t, "remove", "nothing")
	if code != exitFailure || out != "" {
		t.Errorf("code %d, stdout %q", code, out)
	}
	if !strings.HasPrefix(errOut, "error: removing: ") || strings.HasPrefix(errOut, "{") {
		t.Errorf("stderr = %q", errOut)
	}
}

func TestFailureIsJSONOnStderr(t *testing.T) {
	cliProject(t)
	code, out, errOut := runCLI(t, "remove", "nothing", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitFailure || out != "" || !strings.HasPrefix(e.Error, "removing: ") {
		t.Errorf("code %d, stdout %q, error %+v", code, out, e)
	}
	if e.Usage != "" {
		t.Errorf("a failure is not a usage error: %+v", e)
	}
}

func TestStatusWithoutServeFailsAsJSON(t *testing.T) {
	cliProject(t)
	code, out, errOut := runCLI(t, "status", "-p", "1", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitFailure || out != "" {
		t.Errorf("code %d, stdout %q", code, out)
	}
}

func TestProjectCommandsPrintResults(t *testing.T) {
	cliProject(t)

	var init initResult
	code, out, _ := runCLI(t, "init", "--json")
	oneJSONLine(t, out, &init)
	if code != exitOK || !slices.Contains(init.Created, "chain.toml") || !slices.Contains(init.Created, "client/") || init.Name == "" {
		t.Errorf("init: code %d, %+v", code, init)
	}

	// Flags may come before or after the argument, with one dash or two.
	for _, args := range [][]string{
		{"add", "Owner/Tool@v1.0.0", "--tool", "--json"},
		{"add", "--json", "-tool", "Owner/Tool@v1.0.0"},
	} {
		var add addResult
		code, out, _ = runCLI(t, args...)
		oneJSONLine(t, out, &add)
		if code != exitOK || add.Kind != "tool" || add.Spec != "Owner/Tool@v1.0.0" || add.Name == "" {
			t.Errorf("%v: code %d, %+v", args, code, add)
		}
	}
	var add addResult
	code, out, _ = runCLI(t, "add", "scope/pkg@1.2.3", "-json")
	oneJSONLine(t, out, &add)
	if code != exitOK || add.Kind != "package" {
		t.Errorf("add package: code %d, %+v", code, add)
	}

	var plan installResult
	code, out, _ = runCLI(t, "install", "--dry-run", "--json")
	oneJSONLine(t, out, &plan)
	if code != exitOK || !plan.DryRun || len(plan.Downloads) != 2 || plan.Packages != 1 || plan.Tools != 1 {
		t.Errorf("install --dry-run: code %d, %+v", code, plan)
	}
	kinds := []string{plan.Downloads[0].Kind, plan.Downloads[1].Kind}
	slices.Sort(kinds)
	if !slices.Equal(kinds, []string{"package", "tool"}) || plan.Downloads[0].Source == "" {
		t.Errorf("downloads = %+v", plan.Downloads)
	}

	var rm removeResult
	code, out, _ = runCLI(t, "remove", "pkg", "--json")
	oneJSONLine(t, out, &rm)
	if code != exitOK || rm.Kind != "package" || rm.Spec != "scope/pkg@1.2.3" {
		t.Errorf("remove: code %d, %+v", code, rm)
	}
}

// Without a terminal to ask, and never in JSON mode, install must not wait
// for an answer: it fails naming the flag that says yes.
func TestInstallNeverPromptsInJSONMode(t *testing.T) {
	cliProject(t)
	os.WriteFile("chain.toml", []byte("[Packages]\nknit = \"sleitnick/knit@1.7.0\"\n"), 0644)

	old := promptIsInteractive
	promptIsInteractive = func() bool { return true } // even with a terminal
	t.Cleanup(func() { promptIsInteractive = old })

	code, out, errOut := runCLI(t, "install", "--json")
	var e jsonError
	oneJSONLine(t, errOut, &e)
	if code != exitUsage || out != "" {
		t.Errorf("code %d, stdout %q", code, out)
	}
	if !strings.Contains(e.Error, "install -y") || !strings.HasPrefix(e.Usage, "chainlink install") {
		t.Errorf("the error should name the flag to pass: %+v", e)
	}
	if ok, err := confirm("Proceed?"); ok || err == nil {
		t.Errorf("confirm in JSON mode = %v, %v", ok, err)
	}
}

func TestVersionAndBuildAndSourcemapResults(t *testing.T) {
	dir := cliProject(t)

	var v versionResult
	code, out, _ := runCLI(t, "version", "--json")
	oneJSONLine(t, out, &v)
	if code != exitOK || v.Name != "chainlink" || v.Version != chainlinkVersion {
		t.Errorf("version: code %d, %+v", code, v)
	}
	// The text form is still a plain line on stdout.
	if code, out, _ = runCLI(t, "version"); code != exitOK || out != "" {
		t.Errorf("text version: code %d, JSON stdout %q", code, out)
	}

	runCLI(t, "init")
	os.WriteFile(filepath.Join(dir, "server", "Main.server.luau"), []byte("print('hi')\n"), 0644)

	var b buildResult
	code, out, _ = runCLI(t, "build", "game.rbxlx", "--json")
	oneJSONLine(t, out, &b)
	if code != exitOK || b.Output != "game.rbxlx" || b.Format != "rbxlx" || b.Bytes <= 0 {
		t.Errorf("build: code %d, %+v", code, b)
	}
	if info, err := os.Stat("game.rbxlx"); err != nil || int(info.Size()) != b.Bytes {
		t.Errorf("game.rbxlx: %v, reported %d bytes", err, b.Bytes)
	}
	if code, _, errOut := runCLI(t, "build", "game.txt", "--json"); code != exitFailure || !strings.Contains(errOut, "unknown output format") {
		t.Errorf("build to .txt: code %d, stderr %q", code, errOut)
	}

	var sm sourcemapResult
	code, out, _ = runCLI(t, "sourcemap", "-o", "sourcemap.json", "--json")
	oneJSONLine(t, out, &sm)
	if code != exitOK || sm.Output != "sourcemap.json" || sm.Bytes <= 0 {
		t.Errorf("sourcemap: code %d, %+v", code, sm)
	}

}

// luau-lsp calls `chainlink sourcemap` with flags chainlink has no use for.
func TestSourcemapToleratesLuauLspFlags(t *testing.T) {
	cliProject(t)
	runCLI(t, "init")
	code, out, errOut := runCLI(t, "sourcemap", "--output", "map.json", "--watch", "default.project.json")
	if code != exitOK || out != "" || errOut != "" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if _, err := os.Stat("map.json"); err != nil {
		t.Error(err)
	}
	// ... but -h is still help.
	var h commandHelp
	code, out, _ = runCLI(t, "sourcemap", "--output", "map.json", "--bogus", "-h", "--json")
	oneJSONLine(t, out, &h)
	if code != exitOK || h.Name != "sourcemap" || len(h.Flags) != 1 || h.Flags[0].Name != "output" || !slices.Equal(h.Flags[0].Aliases, []string{"o"}) {
		t.Errorf("code %d, %+v", code, h)
	}
}

func TestLoginResultsNeverEchoTheToken(t *testing.T) {
	cliProject(t)
	const secret = "s3cr3t-token-value"

	var r loginResult
	code, out, _ := runCLI(t, "login", "--api", "https://registry.test", "--token", secret, "--json")
	oneJSONLine(t, out, &r)
	if code != exitOK || !r.Saved || r.API != "https://registry.test" || strings.Contains(out, secret) {
		t.Errorf("login: code %d, %q", code, out)
	}

	code, out, _ = runCLI(t, "login-cloud", "--api-key", secret, "--json")
	oneJSONLine(t, out, &r)
	if code != exitOK || !r.Saved || strings.Contains(out, secret) {
		t.Errorf("login-cloud: code %d, %q", code, out)
	}
	if tok, err := getToken("https://registry.test"); err != nil || tok != secret {
		t.Errorf("token not saved: %q, %v", tok, err)
	}
}

func TestSkillsResult(t *testing.T) {
	dir := cliProject(t)
	target := filepath.Join(dir, "skills-out")

	var r skillsResult
	code, out, _ := runCLI(t, "skills", "chnlk-vide", "--path", target, "--json")
	oneJSONLine(t, out, &r)
	if code != exitOK || r.Target != target || !slices.Equal(r.Installed, []string{"chnlk-vide"}) || len(r.UpToDate) != 0 {
		t.Errorf("first install: code %d, %+v", code, r)
	}
	code, out, _ = runCLI(t, "skills", "--path", target, "chnlk-vide", "--json")
	oneJSONLine(t, out, &r)
	if code != exitOK || !slices.Equal(r.UpToDate, []string{"chnlk-vide"}) || len(r.Installed) != 0 {
		t.Errorf("second install: code %d, %+v", code, r)
	}

	if code, _, _ = runCLI(t, "skills", "--project", "--path", target, "--json"); code != exitUsage {
		t.Errorf("--project with --path: code %d", code)
	}

	code, out, _ = runCLI(t, "skills", "chnlk-vide", "--project", "--json")
	oneJSONLine(t, out, &r)
	if code != exitOK || r.AgentsFile != "created" || !strings.HasSuffix(r.Target, filepath.Join(".claude", "skills")) {
		t.Errorf("--project: code %d, %+v", code, r)
	}
}

func TestAssetsDryRunResult(t *testing.T) {
	cliProject(t)
	runCLI(t, "init")
	os.MkdirAll("assets", 0755)
	// A tiny PNG: signature plus an IHDR chunk is enough to be recognised.
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	os.WriteFile(filepath.Join("assets", "icon.png"), png, 0644)

	var r assetsResult
	code, out, _ := runCLI(t, "assets", "--dry-run", "--json")
	oneJSONLine(t, out, &r)
	if code != exitOK || !r.DryRun || len(r.Uploads) != 1 || r.Uploads[0].Path != "assets/icon.png" || r.Uploads[0].Type != "Image" {
		t.Errorf("code %d, %+v", code, r)
	}
	if r.Failed == nil || r.Forgotten == nil {
		t.Errorf("lists should be [] not null: %s", out)
	}
	if _, err := os.Stat(assetLockName); err == nil {
		t.Error("--dry-run wrote the lock file")
	}
}

func TestParseTakesFlagsAnywhere(t *testing.T) {
	f := newFlags("x", "")
	name := f.String("name", "", "")
	v := f.Bool("v", false, "")
	if err := f.Parse([]string{"a", "--name", "n", "b", "-v", "c"}); err != nil {
		t.Fatal(err)
	}
	if *name != "n" || !*v || !slices.Equal(f.Args(), []string{"a", "b", "c"}) {
		t.Errorf("name=%q v=%v args=%v", *name, *v, f.Args())
	}

	f = newFlags("x", "")
	name = f.String("name", "", "")
	if err := f.Parse([]string{"--name=1", "--", "--name", "2"}); err != nil {
		t.Fatal(err)
	}
	if *name != "1" || !slices.Equal(f.Args(), []string{"--name", "2"}) {
		t.Errorf("-- should end the flags: name=%q args=%v", *name, f.Args())
	}
	if err := newFlags("x", "").Parse([]string{"--json"}); err != nil || !jsonMode {
		t.Errorf("--json: %v, jsonMode %v", err, jsonMode)
	}
	if err := newFlags("x", "").Parse(nil); err != nil || jsonMode {
		t.Errorf("without --json: %v, jsonMode %v", err, jsonMode)
	}
}

func TestJSONModeMovesStatusLinesToStderr(t *testing.T) {
	var buf strings.Builder
	old := uiOut
	uiOut = &buf
	t.Cleanup(func() { uiOut = old; setJSONMode(false) })

	setJSONMode(true)
	if uiOut != os.Stderr {
		t.Error("JSON mode should send status lines to stderr")
	}
	setJSONMode(false)
	if uiOut != &buf {
		t.Error("leaving JSON mode should put uiOut back")
	}
}

// commandNames returns every command name, sorted.
func commandNames() []string {
	var names []string
	for _, c := range commands() {
		names = append(names, c.name)
	}
	slices.Sort(names)
	return names
}
