package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// ---------- The catalog ----------

// errorCodesPagePath is the docs page that lists the codes, from src/.
var errorCodesPagePath = filepath.Join("..", "docs", "usage", "errors.md")

// writeErrorCodes makes TestErrorCodesPage write the page instead of
// comparing it: go test -run TestErrorCodesPage -args -write-error-codes
var writeErrorCodes = flag.Bool("write-error-codes", false, "write docs/usage/errors.md from the codes declared in errcodes.go")

// errorCodesPage renders docs/usage/errors.md from the declared codes.
func errorCodesPage() string {
	var b strings.Builder
	b.WriteString("<!-- Generated from the codes declared in src/errcodes.go. Don't edit this page: change the declarations, then run `go test -run TestErrorCodesPage -args -write-error-codes` in src/. The same test fails when the page and the declarations differ. -->\n")
	b.WriteString(`# Error codes

With ` + "`--json`" + `, a command that fails prints one line of JSON on stderr:

` + "```json" + `
{"error": "checking sync status: chainlink serve is not running on 127.0.0.1:8013 (...)", "code": "serve-not-running"}
` + "```" + `

- ` + "`error`" + ` is a message for people. It may be reworded, so don't match its text.
- ` + "`code`" + ` names the kind of failure. Branch on it: a code is unique and is never renamed or given another meaning. New codes may be added.
- ` + "`usage`" + ` is the command's usage line, present when the command was called wrongly (exit code 2).

A failure that a caller would not handle differently from any other has no code, and then the ` + "`code`" + ` field is absent: read the message.

` + "`chainlink check`" + ` and ` + "`chainlink status`" + ` exit 1 with their result on stdout and nothing on stderr when the check fails or Studio is out of sync. The result's own ` + "`code`" + ` field then says why (the rows below that start with "` + "`check`" + ` result" or "` + "`status`" + ` result"), and is absent when all is well. ` + "`chainlink assets`" + ` prints both: the result on stdout, with a ` + "`code`" + ` for each entry of ` + "`failed`" + ` that has one, and ` + "`upload-failed`" + ` on stderr.

` + "`chainlink help --json`" + ` lists the same codes under ` + "`error_codes`" + `, each with its ` + "`meaning`" + ` and ` + "`action`" + `.

| Code | Meaning | What to do |
| --- | --- | --- |
`)
	for _, c := range errorCodes {
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", c.Code, c.Meaning, c.Action)
	}
	return b.String()
}

// The docs page is generated from the declarations; this fails when the two
// differ, and rewrites the page when run with -args -write-error-codes.
func TestErrorCodesPage(t *testing.T) {
	want := errorCodesPage()
	if *writeErrorCodes {
		if err := os.WriteFile(errorCodesPagePath, []byte(want), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(errorCodesPagePath)
	if err != nil {
		t.Fatalf("%v\nwrite it with: go test -run TestErrorCodesPage -args -write-error-codes", err)
	}
	// A Windows checkout may have CRLF line endings.
	if got := strings.ReplaceAll(string(data), "\r\n", "\n"); got != want {
		t.Errorf("%s differs from the codes declared in errcodes.go.\n"+
			"Regenerate it (in src/): go test -run TestErrorCodesPage -args -write-error-codes\n%s",
			errorCodesPagePath, firstDifference(got, want))
	}
	for _, c := range errorCodes {
		if !strings.Contains(want, "| `"+string(c.Code)+"` |") {
			t.Errorf("the page has no row for %q", c.Code)
		}
	}
}

// firstDifference shows the first line on which got and want differ.
func firstDifference(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			return fmt.Sprintf("line %d:\n  page:         %q\n  declarations: %q", i+1, gl, wl)
		}
	}
	return ""
}

var kebabCase = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

func TestErrorCodesAreUniqueAndKebabCase(t *testing.T) {
	if len(errorCodes) == 0 {
		t.Fatal("no codes declared")
	}
	seen := map[errorCode]bool{}
	for _, c := range errorCodes {
		if seen[c.Code] {
			t.Errorf("code %q is declared twice", c.Code)
		}
		seen[c.Code] = true
		if !kebabCase.MatchString(string(c.Code)) {
			t.Errorf("code %q is not kebab-case", c.Code)
		}
		if len(c.Code) > 32 {
			t.Errorf("code %q is longer than 32 characters", c.Code)
		}
		for name, text := range map[string]string{"meaning": c.Meaning, "action": c.Action} {
			switch {
			case strings.TrimSpace(text) == "":
				t.Errorf("code %q has no %s", c.Code, name)
			case strings.ContainsAny(text, "\n|"):
				t.Errorf("the %s of %q must be one line without '|' (it is a table cell of the docs page)", name, c.Code)
			case !strings.HasSuffix(text, "."):
				t.Errorf("the %s of %q should be a sentence ending in a period", name, c.Code)
			}
		}
	}
}

func TestHelpJSONListsErrorCodes(t *testing.T) {
	code, out, _ := runCLI(t, "help", "--json")
	if code != exitOK {
		t.Fatalf("code = %d", code)
	}
	var h struct {
		ErrorCodes []map[string]string `json:"error_codes"`
	}
	oneJSONLine(t, out, &h)
	if len(h.ErrorCodes) != len(errorCodes) {
		t.Fatalf("help lists %d codes, %d are declared", len(h.ErrorCodes), len(errorCodes))
	}
	for i, c := range errorCodes {
		got := h.ErrorCodes[i]
		if got["code"] != string(c.Code) || got["meaning"] != c.Meaning || got["action"] != c.Action {
			t.Errorf("error_codes[%d] = %v, want %+v", i, got, c)
		}
	}
}

// ---------- Codes and wrapping ----------

func TestErrorCodeSurvivesWrapping(t *testing.T) {
	inner := codedf(codeNotFound, "no release %s", "v9")
	wrapped := fmt.Errorf("installing: %w", fmt.Errorf("tool x: %w", inner))
	if got := errorCodeOf(wrapped); got != codeNotFound {
		t.Errorf("code after wrapping twice = %q", got)
	}
	if got := wrapped.Error(); got != "installing: tool x: no release v9" {
		t.Errorf("a code changed the message: %q", got)
	}
	var ce *codedError
	if !errors.As(wrapped, &ce) || ce.code != codeNotFound {
		t.Errorf("errors.As did not find the coded error: %v", ce)
	}

	// The outermost code wins, unless the wrapper only fills in a missing one.
	if got := errorCodeOf(withCode(codeNetworkError, wrapped)); got != codeNetworkError {
		t.Errorf("withCode over a coded error = %q", got)
	}
	if got := errorCodeOf(withCodeIfNone(codeToolMissing, wrapped)); got != codeNotFound {
		t.Errorf("withCodeIfNone over a coded error = %q", got)
	}
	if got := errorCodeOf(withCodeIfNone(codeToolMissing, errors.New("disk full"))); got != codeToolMissing {
		t.Errorf("withCodeIfNone over a plain error = %q", got)
	}

	// Sentinels are still found through a code.
	if err := chainTomlError(fmt.Errorf("open chain.toml: %w", fs.ErrNotExist)); !errors.Is(err, fs.ErrNotExist) || errorCodeOf(err) != codeNotAProject {
		t.Errorf("missing chain.toml: %v (%q)", err, errorCodeOf(err))
	}
	if got := errorCodeOf(chainTomlError(errors.New("toml: line 1: expected key"))); got != codeInvalidChainToml {
		t.Errorf("malformed chain.toml = %q", got)
	}

	if withCode(codeNotFound, nil) != nil || withCodeIfNone(codeNotFound, nil) != nil {
		t.Error("a nil error got a code")
	}
	if got := errorCodeOf(nil); got != "" {
		t.Errorf("errorCodeOf(nil) = %q", got)
	}
	if got := errorCodeOf(errors.New("plain")); got != "" {
		t.Errorf("a plain error has code %q", got)
	}
	if got := errorCodeOf(fmt.Errorf("x: %w", &usageError{msg: "bad flag"})); got != codeUsage {
		t.Errorf("a usage error has code %q", got)
	}
}

func TestListenErrorOnlyCodesAPortInUse(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_, err = net.Listen("tcp", ln.Addr().String())
	if err == nil {
		t.Skip("this platform let two listeners share a port")
	}
	if got := errorCodeOf(listenError(fmt.Errorf("%w\nhint", err))); got != codePortInUse {
		t.Errorf("port in use: code %q for %v", got, err)
	}
	if got := errorCodeOf(listenError(errors.New("listen tcp: permission denied"))); got != "" {
		t.Errorf("another listen error got code %q", got)
	}
}

// ---------- What the CLI prints ----------

// codedJSONError is the JSON form of an error on stderr.
type codedJSONError struct {
	Error string    `json:"error"`
	Usage string    `json:"usage"`
	Code  errorCode `json:"code"`
}

// failureCode runs `chainlink args... --json`, which must exit with wantExit,
// print no result and print one JSON error; it returns that error's code.
func failureCode(t *testing.T, wantExit int, args ...string) errorCode {
	t.Helper()
	exit, out, errOut := runCLI(t, append(args, "--json")...)
	var e codedJSONError
	oneJSONLine(t, errOut, &e)
	if exit != wantExit || out != "" {
		t.Errorf("chainlink %s: exit %d (want %d), stdout %q, error %q", strings.Join(args, " "), exit, wantExit, out, e.Error)
	}
	if (e.Usage != "") != (wantExit == exitUsage) {
		t.Errorf("chainlink %s: usage %q with exit %d", strings.Join(args, " "), e.Usage, exit)
	}
	return e.Code
}

// roundTripFunc is an http.RoundTripper made of a function.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stubHTTPClient makes *client answer every request with what respond
// returns (a status and a body), or fail to connect when respond is nil.
func stubHTTPClient(t *testing.T, client **http.Client, respond func(*http.Request) (int, string)) {
	t.Helper()
	old := *client
	t.Cleanup(func() { *client = old })
	*client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if respond == nil {
			return nil, errors.New("dial tcp: connection refused")
		}
		status, body := respond(r)
		return &http.Response{
			StatusCode: status,
			Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})}
}

// fakeGitHubStatus points GitHub release lookups at a server that answers
// every request with status.
func fakeGitHubStatus(t *testing.T, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, http.StatusText(status), status)
	}))
	t.Cleanup(srv.Close)
	old := githubAPIBase
	githubAPIBase = srv.URL
	t.Cleanup(func() { githubAPIBase = old })
	t.Setenv("GITHUB_TOKEN", "")
}

// writeChainToml writes chain.toml in the working directory.
func writeChainToml(t *testing.T, content string) {
	t.Helper()
	if err := os.WriteFile("chain.toml", []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

const (
	chainTomlWithPackage = "[Packages]\nknit = \"sleitnick/knit@1.7.0\"\n"
	chainTomlWithTool    = "[Tools]\ntool = \"Owner/Tool@1.0.0\"\n"
	chainTomlPublishable = "[Package]\nName = \"scope/pkg\"\nVersion = \"1.0.0\"\n"
)

// statusResultCode runs `chainlink status --json` against s, which must exit
// 1 with its result on stdout and nothing on stderr, and returns the
// result's code.
func statusResultCode(t *testing.T, s *Server, setup func(ts *httptest.Server)) errorCode {
	t.Helper()
	serveSetLongPoll(t, time.Minute)
	statusResetWarnings(t)
	ts := serveHTTP(t, s)
	out := statusCommandSetup(t, ts, "")
	if setup != nil {
		setup(ts)
	}
	exit, _, errOut := runCLI(t, "status", "--json")
	if exit != exitFailure || errOut != "" {
		t.Errorf("status: exit %d, stderr %q", exit, errOut)
	}
	var st StatusResponse
	oneJSONLine(t, out.String(), &st)
	if st.InSync {
		t.Errorf("in sync: %s", out)
	}
	// What serve sends on /status says the same.
	if served := s.status(); served.Code != st.Code {
		t.Errorf("serve reports %q, the command %q", served.Code, st.Code)
	}
	return st.Code
}

// codeScenarios has, for every declared code, a failure that carries it. Each
// returns the code the CLI reported. TestEveryErrorCodeIsExercised fails for
// a code that has no scenario here.
var codeScenarios = map[errorCode]func(t *testing.T) errorCode{
	codeUsage: func(t *testing.T) errorCode {
		cliProject(t)
		return failureCode(t, exitUsage, "status", "--bogus")
	},
	codeUnknownCommand: func(t *testing.T) errorCode {
		return failureCode(t, exitUsage, "frobnicate")
	},
	codeConfirmationRequired: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, chainTomlWithPackage)
		return failureCode(t, exitUsage, "install")
	},

	codeNotAProject: func(t *testing.T) errorCode {
		cliProject(t)
		for _, args := range [][]string{{"check"}, {"remove", "x"}, {"publish"}, {"install", "--dry-run"}} {
			if got := failureCode(t, exitFailure, args...); got != codeNotAProject {
				t.Errorf("%v without a chain.toml: code %q", args, got)
			}
		}
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeAlreadyAProject: func(t *testing.T) errorCode {
		cliProject(t)
		if exit, _, errOut := runCLI(t, "init", "--json"); exit != exitOK {
			t.Fatalf("first init: exit %d, %s", exit, errOut)
		}
		return failureCode(t, exitFailure, "init")
	},
	codeInvalidChainToml: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, "[Tools\n")
		for _, args := range [][]string{{"remove", "x"}, {"add", "a/b@1"}, {"check"}, {"publish-place", "--place", "1"}} {
			if got := failureCode(t, exitFailure, args...); got != codeInvalidChainToml {
				t.Errorf("%v with a malformed chain.toml: code %q", args, got)
			}
		}
		writeChainToml(t, "Tools = 1\n")
		if got := failureCode(t, exitFailure, "add", "Owner/Tool@1", "--tool"); got != codeInvalidChainToml {
			t.Errorf("add with Tools = 1: code %q", got)
		}
		writeChainToml(t, "[Tools\n")
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeInvalidSpec: func(t *testing.T) errorCode {
		cliProject(t)
		for _, args := range [][]string{{"add", "nonsense"}, {"add", "NoTag", "--tool"}} {
			if got := failureCode(t, exitFailure, args...); got != codeInvalidSpec {
				t.Errorf("%v: code %q", args, got)
			}
		}
		writeChainToml(t, "[Tools]\ntool = \"no-tag\"\n")
		if got := failureCode(t, exitFailure, "install", "--dry-run"); got != codeInvalidSpec {
			t.Errorf("a tool spec without a tag in chain.toml: code %q", got)
		}
		writeChainToml(t, "[Packages]\npkg = \"no-version\"\n")
		return failureCode(t, exitFailure, "install", "--dry-run")
	},
	codeMissingSetting: func(t *testing.T) errorCode {
		cliProject(t)
		t.Setenv("ROBLOX_API_KEY", "")
		writeChainToml(t, "[Package]\nName = \"scope/pkg\"\n")
		for _, args := range [][]string{{"publish"}, {"assets"}} {
			if got := failureCode(t, exitFailure, args...); got != codeMissingSetting {
				t.Errorf("%v: code %q", args, got)
			}
		}
		return failureCode(t, exitFailure, "publish-place")
	},

	codeServeNotRunning: func(t *testing.T) errorCode {
		cliProject(t)
		return failureCode(t, exitFailure, "status", "-p", "1")
	},
	codeServeTokenRejected: func(t *testing.T) errorCode {
		cliProject(t)
		return failureCode(t, exitFailure, "status", "-p", answeringPort(t, http.StatusUnauthorized))
	},
	codeServeOutdated: func(t *testing.T) errorCode {
		cliProject(t)
		return failureCode(t, exitFailure, "status", "-p", answeringPort(t, http.StatusNotFound))
	},
	codePortInUse: func(t *testing.T) errorCode {
		cliProject(t)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
		if got := failureCode(t, exitFailure, "ui", "--port", port); got != codePortInUse {
			t.Errorf("ui on a taken port: code %q", got)
		}
		return failureCode(t, exitFailure, "serve", "-p", port)
	},
	codePluginNotConnected: func(t *testing.T) errorCode {
		return statusResultCode(t, serveNewServer(t, defaultConfig()), nil)
	},
	codePlaceLocked: func(t *testing.T) errorCode {
		s := serveNewServer(t, defaultConfig())
		return statusResultCode(t, s, func(ts *httptest.Server) {
			statusReportLock(t, ts, "", "b", "Ada Lovelace") // as the locked-out plugin does
		})
	},
	codeSyncFailed: func(t *testing.T) errorCode {
		s := serveNewServer(t, defaultConfig())
		return statusResultCode(t, s, func(ts *httptest.Server) {
			statusStartPoll(t, ts, s, "a", s.queue.sessionID, 0, "Workspace.Part: cannot set Parent")
		})
	},
	codeSyncPending: func(t *testing.T) errorCode {
		s := serveNewServer(t, defaultConfig())
		return statusResultCode(t, s, func(ts *httptest.Server) {
			// The plugin is handed a change; until its next poll it hasn't applied it.
			stop := statusStartPoll(t, ts, s, "a", s.queue.sessionID, 0, "")
			s.queue.Push(Event{Op: "UPDATE"})
			stop()
		})
	},

	codeCheckFailed: func(t *testing.T) errorCode {
		var out bytes.Buffer
		old := checkOut
		checkOut = &out
		setJSONMode(true)
		t.Cleanup(func() { checkOut = old; setJSONMode(false) })

		err := reportCheck(CheckResult{Files: 1, Errors: 1, Diagnostics: []CheckDiagnostic{
			{File: "client/a.luau", Line: 1, Column: 1, Severity: "error", Code: "TypeError", Message: "x", Source: "luau-lsp"},
		}})
		if !errors.Is(err, errCheckFailed) {
			t.Errorf("err = %v", err)
		}
		// The result on stdout is the whole report: nothing goes to stderr.
		var errOut bytes.Buffer
		oldErr := cliErr
		cliErr = &errOut
		defer func() { cliErr = oldErr }()
		if exit := report("checking", err); exit != exitFailure || errOut.Len() != 0 {
			t.Errorf("exit %d, stderr %q", exit, errOut.String())
		}
		var res CheckResult
		oneJSONLine(t, out.String(), &res)
		return res.Code
	},
	codeToolMissing: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, chainTomlPublishable)
		// An install of luau-lsp that holds no executable.
		spec, err := parseToolSpec(defaultLuauLspSpec)
		if err != nil {
			t.Fatal(err)
		}
		home, _ := os.UserHomeDir()
		if err := os.MkdirAll(filepath.Join(home, ".chainlink", "tools", spec.Name, spec.Tag), 0755); err != nil {
			t.Fatal(err)
		}
		return failureCode(t, exitFailure, "check")
	},

	codeRegistryTokenMissing: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, chainTomlPublishable)
		// The registry's index says it logs in through GitHub.
		stubHTTPClient(t, &registryClient, func(*http.Request) (int, string) {
			return http.StatusOK, `{"api": "https://registry.test", "github_oauth_id": "abc"}`
		})
		if got := failureCode(t, exitUsage, "login"); got != codeRegistryTokenMissing {
			t.Errorf("login that needs a browser: code %q", got)
		}
		return failureCode(t, exitFailure, "publish")
	},
	codeRegistryTokenRejected: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, chainTomlPublishable)
		stubHTTPClient(t, &registryClient, func(r *http.Request) (int, string) {
			if r.Method == "POST" {
				return http.StatusUnauthorized, `{"message": "bad token"}`
			}
			return http.StatusNotFound, ""
		})
		return failureCode(t, exitFailure, "publish", "--token", "stale")
	},
	codeAudioCheckFailed: func(t *testing.T) errorCode {
		cliProject(t)
		audioStub(t)
		// Like check, the result on stdout is the whole report.
		exit, out, errOut := runCLI(t, "audio", "check", "0", "--json")
		var res audioCheckResult
		oneJSONLine(t, out, &res)
		if exit != exitFailure || errOut != "" || res.Failed != 1 {
			t.Errorf("exit %d, stderr %q, result %s", exit, errOut, out)
		}
		return res.Code
	},

	codeCloudKeyMissing: func(t *testing.T) errorCode {
		cliProject(t)
		t.Setenv("ROBLOX_API_KEY", "")
		cloudStdin(t, "")
		if got := failureCode(t, exitFailure, "login-cloud"); got != codeCloudKeyMissing {
			t.Errorf("login-cloud without a key: code %q", got)
		}
		return failureCode(t, exitFailure, "publish-place", "--place", "1")
	},
	codeCloudKeyRejected: func(t *testing.T) errorCode {
		cliProject(t)
		os.WriteFile("place.rbxl", []byte("<roblox!"), 0644)
		stubHTTPClient(t, &robloxClient, func(*http.Request) (int, string) {
			return http.StatusForbidden, `{"message": "insufficient scope"}`
		})
		return failureCode(t, exitFailure, "publish-place", "place.rbxl", "--place", "1", "--api-key", "stale")
	},

	codeNetworkError: func(t *testing.T) errorCode {
		cliProject(t)
		os.WriteFile("place.rbxl", []byte("<roblox!"), 0644)
		stubHTTPClient(t, &robloxClient, nil)
		if got := failureCode(t, exitFailure, "publish-place", "place.rbxl", "--place", "1", "--api-key", "k"); got != codeNetworkError {
			t.Errorf("publish-place without a connection: code %q", got)
		}
		writeChainToml(t, chainTomlPublishable)
		stubHTTPClient(t, &registryClient, nil)
		if got := failureCode(t, exitFailure, "publish", "--token", "t"); got != codeNetworkError {
			t.Errorf("publish without a connection: code %q", got)
		}

		// A registry that nothing listens on.
		srv := httptest.NewServer(http.NotFoundHandler())
		old := packageRegistryAPI
		packageRegistryAPI = srv.URL
		t.Cleanup(func() { packageRegistryAPI = old })
		srv.Close()
		writeChainToml(t, chainTomlWithPackage)
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeDownloadFailed: func(t *testing.T) errorCode {
		cliProject(t)
		installNewFakePackageRegistry(t).fail.Store(true) // answers 503
		writeChainToml(t, chainTomlWithPackage)
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeRateLimited: func(t *testing.T) errorCode {
		cliProject(t)
		fakeGitHubStatus(t, http.StatusForbidden)
		writeChainToml(t, chainTomlWithTool)
		if got := failureCode(t, exitFailure, "update", "--check"); got != codeRateLimited {
			t.Errorf("update --check when rate limited: code %q", got)
		}
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeNotFound: func(t *testing.T) errorCode {
		cliProject(t)
		installNewFakePackageRegistry(t) // has no packages
		writeChainToml(t, chainTomlWithPackage)
		if got := failureCode(t, exitFailure, "install", "-y"); got != codeNotFound {
			t.Errorf("a package the registry doesn't have: code %q", got)
		}
		fakeGitHubStatus(t, http.StatusNotFound)
		writeChainToml(t, chainTomlWithTool)
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeNoPlatformAsset: func(t *testing.T) errorCode {
		cliProject(t)
		t.Setenv("GITHUB_TOKEN", "")
		g := installNewFakeGitHub(t, "Owner/Tool")
		g.tags["1.0.0"] = []string{"tool-plan9-mips.zip"}
		writeChainToml(t, chainTomlWithTool)
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeVerificationFailed: func(t *testing.T) errorCode {
		cliProject(t)
		w := installNewFakePackageRegistry(t)
		w.pkgs["sleitnick/knit/1.7.0"] = installMakeZip(t, []installEntry{{Name: "src/init.luau", Body: "return {}"}})
		writeChainToml(t, chainTomlWithPackage)
		// chain.lock pins another file than the registry serves.
		lock := &lockFile{Packages: map[string]lockPackage{"sleitnick/knit@1.7.0": {URL: "x", SHA256: strings.Repeat("1", 64)}}}
		if _, err := writeLockFile(lockFileName, lock); err != nil {
			t.Fatal(err)
		}
		return failureCode(t, exitFailure, "install", "-y")
	},
	codeCacheDiffersFromLock: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, "[Tools]\nluau-lsp = \""+defaultLuauLspSpec+"\"\n")
		// luau-lsp is cached, and its receipt says it came from another file
		// than chain.lock pins, so check must not run it.
		spec, err := parseToolSpec(defaultLuauLspSpec)
		if err != nil {
			t.Fatal(err)
		}
		home, _ := os.UserHomeDir()
		dir := filepath.Join(home, ".chainlink", "tools", spec.Name, spec.Tag)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		receipt := installReceipt{Spec: defaultLuauLspSpec, Platform: lockPlatform(), Tag: spec.Tag, Asset: "luau-lsp.zip", URL: "x", SHA256: strings.Repeat("9", 64)}
		if err := writeReceipt(home, dir, receipt); err != nil {
			t.Fatal(err)
		}
		lock := &lockFile{Tools: map[string]lockTool{defaultLuauLspSpec: {
			Tag:    spec.Tag,
			Assets: map[string]lockAsset{lockPlatform(): {Name: "luau-lsp.zip", SHA256: strings.Repeat("1", 64)}},
		}}}
		if _, err := writeLockFile(lockFileName, lock); err != nil {
			t.Fatal(err)
		}
		return failureCode(t, exitFailure, "check")
	},

	codeVersionExists: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, chainTomlPublishable)
		stubHTTPClient(t, &registryClient, func(r *http.Request) (int, string) {
			if r.Method == "POST" {
				return http.StatusConflict, ""
			}
			return http.StatusNotFound, ""
		})
		return failureCode(t, exitFailure, "publish", "--token", "t")
	},
	codeUploadFailed: func(t *testing.T) errorCode {
		cliProject(t)
		writeChainToml(t, "[Roblox]\nUserId = 1\n")
		os.MkdirAll("assets", 0755)
		png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
		os.WriteFile(filepath.Join("assets", "icon.png"), png, 0644)
		stubHTTPClient(t, &robloxClient, func(*http.Request) (int, string) {
			return http.StatusUnauthorized, `{"message": "bad key"}`
		})

		// assets prints both: what happened to each file, and the error.
		exit, out, errOut := runCLI(t, "assets", "--api-key", "stale", "--json")
		var res assetsResult
		oneJSONLine(t, out, &res)
		if exit != exitFailure || len(res.Failed) != 1 || res.Failed[0].Code != codeCloudKeyRejected || res.Failed[0].Error == "" {
			t.Errorf("exit %d, result %s", exit, out)
		}
		var e codedJSONError
		oneJSONLine(t, errOut, &e)
		return e.Code
	},
}

// answeringPort is the port of a server that answers every request with status.
func answeringPort(t *testing.T, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Port()
}

// Every declared code is carried by a failure the CLI can report, and no
// scenario is left for a code that is gone.
func TestEveryErrorCodeIsExercised(t *testing.T) {
	declared := map[errorCode]bool{}
	for _, c := range errorCodes {
		declared[c.Code] = true
		scenario := codeScenarios[c.Code]
		if scenario == nil {
			t.Errorf("code %q is declared but no test exercises it: add a scenario to codeScenarios", c.Code)
			continue
		}
		t.Run(string(c.Code), func(t *testing.T) {
			if got := scenario(t); got != c.Code {
				t.Errorf("code = %q, want %q", got, c.Code)
			}
		})
	}
	for code := range codeScenarios {
		if !declared[code] {
			t.Errorf("codeScenarios has %q, which is not declared", code)
		}
	}
}

// A tool that could not be installed keeps the code of what stopped it.
func TestMissingToolKeepsTheCauseCode(t *testing.T) {
	cliProject(t)
	writeChainToml(t, chainTomlPublishable)
	fakeGitHubStatus(t, http.StatusForbidden)
	if got := failureCode(t, exitFailure, "check"); got != codeRateLimited {
		t.Errorf("check when luau-lsp can't be downloaded: code %q", got)
	}
}

func TestErrorWithoutACodeOmitsTheField(t *testing.T) {
	cliProject(t)
	exit, _, errOut := runCLI(t, "build", "game.txt", "--json")
	var e map[string]any
	oneJSONLine(t, errOut, &e)
	if _, has := e["code"]; exit != exitFailure || has || e["error"] == "" {
		t.Errorf("exit %d, error %s", exit, errOut)
	}
}

func TestResultsInSyncOrPassingHaveNoCode(t *testing.T) {
	var out bytes.Buffer
	old := checkOut
	checkOut = &out
	setJSONMode(true)
	t.Cleanup(func() { checkOut = old; setJSONMode(false) })
	if err := reportCheck(CheckResult{Files: 2, Warnings: 1, Diagnostics: []CheckDiagnostic{}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), `"code"`) {
		t.Errorf("a passing check has a code: %s", out.String())
	}

	if got := statusCode(StatusResponse{InSync: true}); got != "" {
		t.Errorf("in sync: code %q", got)
	}
	data, err := json.Marshal(StatusResponse{InSync: true})
	if err != nil || strings.Contains(string(data), `"code"`) {
		t.Errorf("an in-sync status has a code: %s (%v)", data, err)
	}
}

func TestStatusCodeNamesWhatBlocksSync(t *testing.T) {
	connected := ClientStatus{Connected: true}
	cases := []struct {
		name string
		st   StatusResponse
		want errorCode
	}{
		{"no clients", StatusResponse{}, codePluginNotConnected},
		{"only a plugin that stopped polling", StatusResponse{Clients: []ClientStatus{{Error: "x"}}}, codePluginNotConnected},
		{"no plugin, changes waiting", StatusResponse{Pending: 2}, codePluginNotConnected},
		{"the only plugin is locked out", StatusResponse{Clients: []ClientStatus{{LockedBy: "Ada"}}}, codePlaceLocked},
		{"locked out, changes waiting", StatusResponse{Pending: 2, Clients: []ClientStatus{{}, {LockedBy: "Ada"}}}, codePlaceLocked},
		{"the holder is connected here too", StatusResponse{Clients: []ClientStatus{{Connected: true, Behind: 1}, {LockedBy: "Ada"}}}, codeSyncPending},
		{"a plugin failed", StatusResponse{Clients: []ClientStatus{connected, {Connected: true, Error: "x"}}}, codeSyncFailed},
		{"failed and behind", StatusResponse{Pending: 1, Clients: []ClientStatus{{Connected: true, Error: "x", Behind: 3}}}, codeSyncFailed},
		{"behind", StatusResponse{Clients: []ClientStatus{{Connected: true, Behind: 1}}}, codeSyncPending},
		{"resyncing", StatusResponse{Clients: []ClientStatus{{Connected: true, Resyncing: true}}}, codeSyncPending},
		{"serve still reading", StatusResponse{Pending: 1, Clients: []ClientStatus{connected}}, codeSyncPending},
		{"reloading", StatusResponse{Reloading: true, Clients: []ClientStatus{connected}}, codeSyncPending},
	}
	for _, c := range cases {
		c.st.InSync = statusInSync(c.st)
		if got := statusCode(c.st); got != c.want {
			t.Errorf("%s: code %q, want %q", c.name, got, c.want)
		}
	}
}

// Text mode is as it was: a code never shows in it.
func TestTextErrorsShowNoCode(t *testing.T) {
	cliProject(t)
	exit, out, errOut := runCLI(t, "remove", "nothing")
	if exit != exitFailure || out != "" || !strings.HasPrefix(errOut, "error: removing: could not find chain.toml: ") {
		t.Errorf("exit %d, stdout %q, stderr %q", exit, out, errOut)
	}
	if strings.Contains(errOut, string(codeNotAProject)) || strings.Contains(errOut, "code") {
		t.Errorf("text error mentions a code: %q", errOut)
	}
}
