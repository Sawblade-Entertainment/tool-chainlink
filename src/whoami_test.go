package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// whoamiSecret is the key the tests save. Nothing whoami prints may hold it.
const whoamiSecret = "rbx-k3y-that-must-never-be-printed"

// whoamiFake answers the introspection and username requests of `chainlink
// whoami`, and records what it was asked.
type whoamiFake struct {
	mu         sync.Mutex
	paths      []string
	keys       []string // the apiKey of each introspection
	status     int
	introspect string
	username   string
}

func whoamiStub(t *testing.T, status int, introspect string) *whoamiFake {
	t.Helper()
	f := &whoamiFake{status: status, introspect: introspect, username: `{"id": 234, "name": "Builderman"}`}
	stubHTTPClient(t, &whoamiClient, func(r *http.Request) (int, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Host+r.URL.Path)
		if r.URL.Path == "/api-keys/v1/introspect" {
			body, _ := io.ReadAll(r.Body)
			f.keys = append(f.keys, string(body))
			return f.status, f.introspect
		}
		return http.StatusOK, f.username
	})
	return f
}

const whoamiIntrospection = `{
	"name": "ci key",
	"authorizedUserId": 234,
	"scopes": [
		{"name": "asset", "operations": ["write", "read"], "userIds": ["*"]},
		{"name": "universe-places", "operations": ["write"]}
	],
	"enabled": true,
	"expired": false,
	"expirationTimeUtc": "2027-01-01T12:00:00.000Z"
}`

func whoamiSaveKey(t *testing.T) {
	t.Helper()
	cliProject(t)
	t.Setenv("ROBLOX_API_KEY", "")
	if err := setToken(robloxAPI, whoamiSecret); err != nil {
		t.Fatal(err)
	}
}

func TestWhoamiNamesTheOwnerNeverTheKey(t *testing.T) {
	whoamiSaveKey(t)
	if err := setToken("https://registry.test", "registry-token-value"); err != nil {
		t.Fatal(err)
	}
	fake := whoamiStub(t, http.StatusOK, whoamiIntrospection)

	exit, out, errOut := runCLI(t, "whoami", "--json")
	var res whoamiResult
	oneJSONLine(t, out, &res)
	c := res.Cloud
	if exit != exitOK || res.Code != "" || errOut != "" {
		t.Errorf("exit %d, code %q, stderr %q", exit, res.Code, errOut)
	}
	if !c.Present || c.Source != "auth.toml" || !c.Checked || !c.Usable || c.Error != "" {
		t.Errorf("cloud = %+v", c)
	}
	if c.Name != "ci key" || c.OwnerID != 234 || c.OwnerName != "Builderman" || c.Expires != "2027-01-01T12:00:00.000Z" {
		t.Errorf("cloud = %+v", c)
	}
	if got := strings.Join(c.Scopes, " "); got != "asset:read asset:write universe-places:write" {
		t.Errorf("scopes = %q", got)
	}
	if len(res.Registries) != 1 || res.Registries[0].API != "https://registry.test/" || !res.Registries[0].Present {
		t.Errorf("registries = %+v", res.Registries)
	}

	// Roblox is who the key went to, and only for the introspection.
	if len(fake.keys) != 1 || !strings.Contains(fake.keys[0], whoamiSecret) {
		t.Errorf("introspections: %q", fake.keys)
	}
	if want := "POST apis.roblox.com/api-keys/v1/introspect GET users.roblox.com/v1/users/234"; strings.Join(fake.paths, " ") != want {
		t.Errorf("requests %q, want %q", fake.paths, want)
	}

	var text bytes.Buffer
	printWhoami(&text, res)
	for _, shown := range []string{out, text.String()} {
		if strings.Contains(shown, whoamiSecret) || strings.Contains(shown, "registry-token-value") {
			t.Errorf("a credential was printed:\n%s", shown)
		}
	}
	for _, want := range []string{"saved by login-cloud", "accepted by Roblox", "Builderman (user 234)", "ci key", "asset:read", "token saved for https://registry.test/"} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("text has no %q:\n%s", want, text.String())
		}
	}
}

func TestWhoamiWithNothingSavedExitsOne(t *testing.T) {
	cliProject(t)
	t.Setenv("ROBLOX_API_KEY", "")
	fake := whoamiStub(t, http.StatusOK, whoamiIntrospection)

	exit, out, errOut := runCLI(t, "whoami", "--json")
	var res whoamiResult
	oneJSONLine(t, out, &res)
	if exit != exitFailure || res.Code != codeCloudKeyMissing || errOut != "" {
		t.Errorf("exit %d, code %q, stderr %q", exit, res.Code, errOut)
	}
	if res.Cloud.Present || res.Cloud.Checked || res.Registries == nil || len(res.Registries) != 0 {
		t.Errorf("result %s", out)
	}
	if len(fake.paths) != 0 {
		t.Errorf("asked Roblox with no key: %q", fake.paths)
	}

	// A registry token alone is a login: the missing cloud key is in the result.
	if err := setToken("https://registry.test", "t"); err != nil {
		t.Fatal(err)
	}
	exit, out, _ = runCLI(t, "whoami", "--json")
	res = whoamiResult{}
	oneJSONLine(t, out, &res)
	if exit != exitOK || res.Code != "" || res.Cloud.Present || len(res.Registries) != 1 {
		t.Errorf("exit %d, result %s", exit, out)
	}
}

func TestWhoamiKeyRobloxRefuses(t *testing.T) {
	for _, tt := range []struct {
		name       string
		status     int
		introspect string
		problem    string
	}{
		{"unknown key", http.StatusUnauthorized, `{"code": 16, "message": "Invalid API Key"}`, "Invalid API Key"},
		{"no message", http.StatusForbidden, ``, "Roblox refused the key (403 Forbidden)"},
		{"disabled", http.StatusOK, `{"name": "k", "authorizedUserId": 234, "enabled": false, "expired": false}`, "the key is disabled"},
		{"expired", http.StatusOK, `{"name": "k", "authorizedUserId": 234, "enabled": true, "expired": true}`, "the key has expired"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			whoamiSaveKey(t)
			whoamiStub(t, tt.status, tt.introspect)
			exit, out, _ := runCLI(t, "whoami", "--json")
			var res whoamiResult
			oneJSONLine(t, out, &res)
			c := res.Cloud
			if exit != exitFailure || res.Code != codeCloudKeyRejected {
				t.Errorf("exit %d, code %q", exit, res.Code)
			}
			if !c.Present || !c.Checked || c.Usable || c.Error != tt.problem {
				t.Errorf("cloud = %+v", c)
			}
			if strings.Contains(out, whoamiSecret) {
				t.Errorf("the key was printed: %s", out)
			}
		})
	}
}

// Not reaching Roblox is not a verdict on the key: it is present, unchecked.
func TestWhoamiOfflineAndUnreachable(t *testing.T) {
	whoamiSaveKey(t)
	fake := whoamiStub(t, http.StatusOK, whoamiIntrospection)
	exit, out, _ := runCLI(t, "whoami", "--offline", "--json")
	var res whoamiResult
	oneJSONLine(t, out, &res)
	if exit != exitOK || !res.Cloud.Present || res.Cloud.Checked || res.Cloud.Error != "" || len(fake.paths) != 0 {
		t.Errorf("--offline: exit %d, result %s, requests %q", exit, out, fake.paths)
	}

	for name, stub := range map[string]func(){
		"no connection": func() { stubHTTPClient(t, &whoamiClient, nil) },
		"server error":  func() { whoamiStub(t, http.StatusBadGateway, "<html>") },
		"not JSON":      func() { whoamiStub(t, http.StatusOK, "<html>") },
	} {
		stub()
		exit, out, _ = runCLI(t, "whoami", "--json")
		res = whoamiResult{}
		oneJSONLine(t, out, &res)
		if exit != exitOK || res.Code != "" || !res.Cloud.Present || res.Cloud.Checked || res.Cloud.Usable || res.Cloud.Error == "" {
			t.Errorf("%s: exit %d, result %s", name, exit, out)
		}
		if strings.Contains(out, whoamiSecret) {
			t.Errorf("%s: the key was printed: %s", name, out)
		}
	}
}

func TestWhoamiKeySources(t *testing.T) {
	whoamiSaveKey(t)
	whoamiStub(t, http.StatusOK, whoamiIntrospection)
	source := func(args ...string) string {
		t.Helper()
		_, out, _ := runCLI(t, append([]string{"whoami", "--json"}, args...)...)
		var res whoamiResult
		oneJSONLine(t, out, &res)
		return res.Cloud.Source
	}
	if got := source(); got != "auth.toml" {
		t.Errorf("saved key: source %q", got)
	}
	t.Setenv("ROBLOX_API_KEY", "from-env")
	if got := source(); got != "env" {
		t.Errorf("ROBLOX_API_KEY: source %q", got)
	}
	if got := source("--api-key", "from-flag"); got != "flag" {
		t.Errorf("--api-key: source %q", got)
	}
	if exit, _, _ := runCLI(t, "whoami", "extra", "--json"); exit != exitUsage {
		t.Errorf("whoami with an argument: exit %d", exit)
	}
}
