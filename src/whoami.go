package main

// `chainlink whoami`: which credentials are saved and whose they are, without
// ever printing one. It is the reason not to open ~/.chainlink/auth.toml.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

// robloxUsersAPI answers who a user ID is, without a key.
var robloxUsersAPI = "https://users.roblox.com"

// whoamiClient asks Roblox about a key. The answer is small, so it gives up
// sooner than robloxClient, which waits for place uploads.
var whoamiClient = &http.Client{Timeout: 20 * time.Second}

// cloudIdentity is the Open Cloud API key in `chainlink whoami --json`. It
// has no field for the key itself.
type cloudIdentity struct {
	Present bool `json:"present"`
	// Source is where the key comes from: "flag" (--api-key), "env"
	// (ROBLOX_API_KEY) or "auth.toml" (saved by login-cloud).
	Source string `json:"source,omitempty"`
	// Checked is whether Roblox answered about the key; false with --offline
	// or when Roblox could not be reached (see Error).
	Checked bool `json:"checked"`
	// Usable is whether Roblox accepts the key from this machine: it exists,
	// is enabled and has not expired. Only meaningful when Checked.
	Usable    bool     `json:"usable"`
	Name      string   `json:"name,omitempty"`       // the key's name on the Creator Hub
	OwnerID   int64    `json:"owner_id,omitempty"`   // the user the key acts as
	OwnerName string   `json:"owner_name,omitempty"` // their username, when it could be looked up
	Enabled   *bool    `json:"enabled,omitempty"`    // absent unless Roblox said
	Expired   *bool    `json:"expired,omitempty"`    // absent unless Roblox said
	Expires   string   `json:"expires,omitempty"`    // RFC 3339; empty for a key that never expires
	Scopes    []string `json:"scopes,omitempty"`     // as "asset:read"
	Error     string   `json:"error,omitempty"`      // why the key is not usable, or could not be checked
}

// registryIdentity is one saved package-registry token.
type registryIdentity struct {
	API     string `json:"api"`
	Present bool   `json:"present"`
}

// whoamiResult is what `chainlink whoami --json` prints.
type whoamiResult struct {
	Cloud      cloudIdentity      `json:"cloud"`
	Registries []registryIdentity `json:"registries"`
	// Code is set when the command exits 1: cloud-key-missing when nothing
	// is saved at all, cloud-key-rejected when Roblox refuses the key.
	Code errorCode `json:"code,omitempty"`
}

// errNotLoggedIn makes `chainlink whoami` exit 1 without an "error:" line:
// its result, already printed, says what is missing.
var errNotLoggedIn = errors.New("not logged in")

// cloudKeySource finds the Open Cloud key the way robloxAPIKey does, and says
// where it came from.
func cloudKeySource(flagKey string) (key, source string) {
	if k := strings.TrimSpace(flagKey); k != "" {
		return k, "flag"
	}
	if k := strings.TrimSpace(os.Getenv("ROBLOX_API_KEY")); k != "" {
		return k, "env"
	}
	if k, err := getToken(robloxAPI); err == nil && strings.TrimSpace(k) != "" {
		return strings.TrimSpace(k), "auth.toml"
	}
	return "", ""
}

// introspection is Roblox's answer about an API key
// (POST /api-keys/v1/introspect).
type introspection struct {
	Name             string `json:"name"`
	AuthorizedUserID int64  `json:"authorizedUserId"`
	Scopes           []struct {
		Name       string   `json:"name"`
		Operations []string `json:"operations"`
	} `json:"scopes"`
	Enabled           bool   `json:"enabled"`
	Expired           bool   `json:"expired"`
	ExpirationTimeUtc string `json:"expirationTimeUtc"`
}

// introspectKey asks Roblox about key and fills id in. A key Roblox refuses
// is not an error: id then says why. An error means Roblox was not reached.
func introspectKey(base, key string, id *cloudIdentity) error {
	body, err := json.Marshal(map[string]string{"apiKey": key})
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", base+"/api-keys/v1/introspect", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := whoamiClient.Do(req)
	if err != nil {
		// A transport error can quote the request, never its body, so the key
		// is not in it.
		return withCode(codeNetworkError, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))

	id.Checked = true
	if resp.StatusCode >= 500 {
		id.Checked = false
		return fmt.Errorf("Roblox answered %s", resp.Status)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		id.Error = strings.TrimSpace(e.Message)
		if id.Error == "" {
			id.Error = "Roblox refused the key (" + resp.Status + ")"
		}
		return nil
	}

	var in introspection
	if err := json.Unmarshal(data, &in); err != nil {
		id.Checked = false
		return fmt.Errorf("malformed answer from Roblox: %w", err)
	}
	id.Name, id.OwnerID = in.Name, in.AuthorizedUserID
	id.Enabled, id.Expired, id.Expires = &in.Enabled, &in.Expired, in.ExpirationTimeUtc
	for _, s := range in.Scopes {
		for _, op := range s.Operations {
			id.Scopes = append(id.Scopes, s.Name+":"+op)
		}
		if len(s.Operations) == 0 {
			id.Scopes = append(id.Scopes, s.Name)
		}
	}
	slices.Sort(id.Scopes)
	id.Scopes = slices.Compact(id.Scopes)
	switch {
	case !in.Enabled:
		id.Error = "the key is disabled"
	case in.Expired:
		id.Error = "the key has expired"
	default:
		id.Usable = true
	}
	return nil
}

// robloxUsername looks up a user's name, or returns "" if it can't: the name
// is a convenience next to the ID.
func robloxUsername(base string, id int64) string {
	if id <= 0 {
		return ""
	}
	resp, err := whoamiClient.Get(base + "/v1/users/" + strconv.FormatInt(id, 10))
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var u struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, maxErrorBody)).Decode(&u) != nil {
		return ""
	}
	return u.Name
}

// savedRegistries lists the package registries a token is saved for.
func savedRegistries() ([]registryIdentity, error) {
	store, err := loadAuthStore()
	if err != nil {
		return nil, err
	}
	cloud, _ := normalizeURL(robloxAPI)
	out := []registryIdentity{}
	for _, api := range slices.Sorted(maps.Keys(store.Tokens)) {
		if api == cloud || api == robloxAPI || strings.TrimSpace(store.Tokens[api]) == "" {
			continue
		}
		out = append(out, registryIdentity{API: api, Present: true})
	}
	return out, nil
}

func handleWhoami(args []string) error {
	fs := newFlags("whoami", "[--offline]")
	keyFlag := fs.String("api-key", "", "look at this Open Cloud API key instead of ROBLOX_API_KEY or the saved one")
	offline := fs.Bool("offline", false, "only say what is saved, without asking Roblox whose key it is")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := fs.NoArgs(); err != nil {
		return err
	}

	res := whoamiResult{}
	var err error
	if res.Registries, err = savedRegistries(); err != nil {
		return err
	}
	key, source := cloudKeySource(*keyFlag)
	res.Cloud = cloudIdentity{Present: key != "", Source: source}
	if key != "" && !*offline {
		if err := introspectKey(robloxAPI, key, &res.Cloud); err != nil {
			res.Cloud.Error = "could not ask Roblox about the key: " + err.Error()
		} else if res.Cloud.OwnerID > 0 {
			res.Cloud.OwnerName = robloxUsername(robloxUsersAPI, res.Cloud.OwnerID)
		}
	}

	switch {
	case res.Cloud.Present && res.Cloud.Checked && !res.Cloud.Usable:
		res.Code = codeCloudKeyRejected
	case !res.Cloud.Present && len(res.Registries) == 0:
		res.Code = codeCloudKeyMissing
	}

	if jsonMode {
		if err := emitResult(res); err != nil {
			return err
		}
	} else {
		printWhoami(uiOut, res)
	}
	if res.Code != "" {
		return errNotLoggedIn
	}
	return nil
}

// printWhoami prints res as text. Like the JSON, it names where a key is and
// whose it is, and never the key.
func printWhoami(w io.Writer, res whoamiResult) {
	// line prints "Label       text", padding the label before it is styled.
	line := func(label, format string, a ...any) {
		fmt.Fprintf(w, "%s %s\n", bold(fmt.Sprintf("%-11s", label)), fmt.Sprintf(format, a...))
	}
	detail := func(name, value string) {
		if value != "" {
			line("", "%s %s", dim(fmt.Sprintf("%-7s", name)), value)
		}
	}

	c := res.Cloud
	where := map[string]string{
		"flag":      "passed with --api-key",
		"env":       "set in ROBLOX_API_KEY",
		"auth.toml": "saved by login-cloud",
	}[c.Source]
	switch {
	case !c.Present:
		line("Open Cloud", "no API key: run 'chainlink login-cloud', or set ROBLOX_API_KEY")
	case !c.Checked:
		line("Open Cloud", "key present (%s), not checked with Roblox", where)
	case c.Usable:
		line("Open Cloud", "key present (%s), %s", where, green("accepted by Roblox"))
	default:
		line("Open Cloud", "key present (%s), %s", where, paint(colorOut, "not usable", sgrRed))
	}
	if c.OwnerID > 0 {
		owner := "user " + strconv.FormatInt(c.OwnerID, 10)
		if c.OwnerName != "" {
			owner = c.OwnerName + " (" + owner + ")"
		}
		detail("owner", owner)
	}
	detail("name", c.Name)
	detail("scopes", strings.Join(c.Scopes, ", "))
	if c.Usable {
		expires := c.Expires
		if expires == "" {
			expires = "never"
		}
		detail("expires", expires)
	}
	detail("problem", c.Error)

	if len(res.Registries) == 0 {
		line("Registry", "no token saved ('chainlink login' saves one, for publishing packages)")
	}
	for _, r := range res.Registries {
		line("Registry", "token saved for %s", r.API)
	}
}
