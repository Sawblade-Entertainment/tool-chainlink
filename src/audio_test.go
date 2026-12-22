package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// audioFake is a fake Creator Store and Open Cloud for `chainlink audio`.
type audioFake struct {
	mu       sync.Mutex
	searches []map[string]string // the query of each search
	keyed    []string            // paths that were sent an API key
	lookups  []string            // asset paths asked for, in order

	// search answers a search from its query; nil returns nothing found.
	search func(q map[string]string) (int, string)
	store  map[string]string // asset ID -> Creator Store details JSON
	cloud  map[string]string // asset ID -> Open Cloud asset JSON, for the key "test-key"
}

func audioStub(t *testing.T) *audioFake {
	t.Helper()
	f := &audioFake{store: map[string]string{}, cloud: map[string]string{}}
	old := audioRetryWait
	audioRetryWait = 0
	t.Cleanup(func() { audioRetryWait = old })
	stubHTTPClient(t, &audioClient, func(r *http.Request) (int, string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("x-api-key") != "" {
			f.keyed = append(f.keyed, r.URL.Path)
		}
		switch {
		case r.URL.Path == "/toolbox-service/v2/assets:search":
			q := map[string]string{}
			for k, v := range r.URL.Query() {
				q[k] = strings.Join(v, ",")
			}
			f.searches = append(f.searches, q)
			if f.search == nil {
				return http.StatusOK, `{"creatorStoreAssets": [], "totalResults": 0}`
			}
			return f.search(q)
		case strings.HasPrefix(r.URL.Path, "/toolbox-service/v2/assets/"):
			f.lookups = append(f.lookups, r.URL.Path)
			if body, ok := f.store[strings.TrimPrefix(r.URL.Path, "/toolbox-service/v2/assets/")]; ok {
				return http.StatusOK, body
			}
			return http.StatusNotFound, `{"title": "Not Found", "status": 404}`
		case strings.HasPrefix(r.URL.Path, "/assets/v1/assets/"):
			f.lookups = append(f.lookups, r.URL.Path)
			if r.Header.Get("x-api-key") != "test-key" {
				return http.StatusUnauthorized, `{"message": "Invalid API Key"}`
			}
			if body, ok := f.cloud[strings.TrimPrefix(r.URL.Path, "/assets/v1/assets/")]; ok {
				return http.StatusOK, body
			}
			return http.StatusForbidden, `{"message": "no access"}`
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
		return http.StatusNotFound, ""
	})
	return f
}

// audioStoreJSON is a Creator Store asset: audio unless typeID says otherwise.
func audioStoreJSON(id int64, title, kind, creator string, creatorID int64, seconds, typeID int) string {
	return fmt.Sprintf(`{"creator": {"userId": %d, "name": %q}, "asset": {"id": %d, "name": %q, "title": %q, "assetTypeId": %d, "durationSeconds": %d, "audioType": %q, "category": "cartoon"}}`,
		creatorID, creator, id, title, title, typeID, seconds, kind)
}

func audioPage(total int, assets ...string) string {
	return fmt.Sprintf(`{"creatorStoreAssets": [%s], "totalResults": %d}`, strings.Join(assets, ","), total)
}

func TestAudioSearchAsksTheLicensedCatalogs(t *testing.T) {
	cliProject(t)
	fake := audioStub(t)
	fake.search = func(q map[string]string) (int, string) {
		switch q["userId"] {
		case "7462895450": // ProSoundEffects
			return http.StatusOK, audioPage(40,
				audioStoreJSON(11, "Coin A", "SoundEffect", "ProSoundEffects", 7462895450, 1, audioAssetType),
				audioStoreJSON(12, "Coin B", "SoundEffect", "ProSoundEffects", 7462895450, 0, audioAssetType),
				audioStoreJSON(13, "Coin C", "SoundEffect", "ProSoundEffects", 7462895450, 2, audioAssetType))
		case "7462718749": // APMOfficial
			return http.StatusOK, audioPage(2,
				audioStoreJSON(21, "Sting", "SoundEffect", "APMOfficial", 7462718749, 4, audioAssetType),
				audioStoreJSON(11, "Coin A", "SoundEffect", "ProSoundEffects", 7462895450, 1, audioAssetType))
		}
		t.Errorf("searched an account that publishes no sound effects: %v", q)
		return http.StatusOK, audioPage(0)
	}

	exit, out, errOut := runCLI(t, "audio", "search", "coin", "pickup", "--type", "sfx", "--limit", "4", "--max-seconds", "5", "--json")
	var res audioSearchResult
	oneJSONLine(t, out, &res)
	if exit != exitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", exit, errOut)
	}
	if res.Query != "coin pickup" || !res.Licensed || res.Total != 42 {
		t.Errorf("result %s", out)
	}
	// Each account's best match first, no sound twice, and no more than --limit.
	var ids []string
	for _, h := range res.Results {
		ids = append(ids, h.ID)
		if !h.Licensed || h.Type != "sfx" || h.Asset != "rbxassetid://"+h.ID {
			t.Errorf("hit %+v", h)
		}
	}
	if got := strings.Join(ids, " "); got != "11 21 12 13" {
		t.Errorf("results %q", got)
	}
	if h := res.Results[0]; h.Title != "Coin A" || h.Creator != "ProSoundEffects" || h.Seconds != 1 || h.Category != "cartoon" {
		t.Errorf("first hit %+v", h)
	}

	if len(fake.searches) != 2 || len(fake.keyed) != 0 {
		t.Fatalf("%d searches, keyed %q", len(fake.searches), fake.keyed)
	}
	for _, q := range fake.searches {
		if q["searchCategoryType"] != "Audio" || q["query"] != "coin pickup" || q["audioTypes"] != "SoundEffect" || q["maxPageSize"] != "4" || q["audioMaxDurationSeconds"] != "5" || q["audioMinDurationSeconds"] != "" {
			t.Errorf("query %v", q)
		}
	}
}

func TestAudioSearchAllAndCreator(t *testing.T) {
	cliProject(t)
	fake := audioStub(t)
	fake.search = func(q map[string]string) (int, string) {
		return http.StatusOK, audioPage(1000, audioStoreJSON(5, "Jump", "SoundEffect", "somebody", 99, 1, audioAssetType))
	}
	_, out, _ := runCLI(t, "audio", "search", "jump", "--all", "--json")
	var res audioSearchResult
	oneJSONLine(t, out, &res)
	if res.Licensed || res.Total != 1000 || len(res.Results) != 1 || res.Results[0].Licensed || res.Results[0].CreatorID != 99 {
		t.Errorf("--all: %s", out)
	}
	if len(fake.searches) != 1 || fake.searches[0]["userId"] != "" || fake.searches[0]["audioTypes"] != "" {
		t.Errorf("--all searched %v", fake.searches)
	}

	fake.searches = nil
	runCLI(t, "audio", "search", "jump", "--creator", "99", "--type", "music", "--min-seconds", "30", "--json")
	if len(fake.searches) != 1 || fake.searches[0]["userId"] != "99" || fake.searches[0]["audioTypes"] != "Music" || fake.searches[0]["audioMinDurationSeconds"] != "30" {
		t.Errorf("--creator searched %v", fake.searches)
	}

	// With no --type every licensed account is asked.
	fake.searches = nil
	runCLI(t, "audio", "search", "jump", "--json")
	if len(fake.searches) != len(licensedCreators) {
		t.Errorf("%d searches for %d licensed accounts", len(fake.searches), len(licensedCreators))
	}
}

func TestAudioSearchFailures(t *testing.T) {
	cliProject(t)
	fake := audioStub(t)

	// One account failing leaves the others' results.
	fake.search = func(q map[string]string) (int, string) {
		if q["userId"] == "7462895450" {
			return http.StatusInternalServerError, ""
		}
		return http.StatusOK, audioPage(1, audioStoreJSON(21, "Sting", "SoundEffect", "APMOfficial", 7462718749, 4, audioAssetType))
	}
	exit, out, _ := runCLI(t, "audio", "search", "coin", "--type", "sfx", "--json")
	var res audioSearchResult
	oneJSONLine(t, out, &res)
	if exit != exitOK || len(res.Results) != 1 {
		t.Errorf("one account down: exit %d, %s", exit, out)
	}

	// All of them failing is the command failing; 429 is retried first.
	fake.searches = nil
	fake.search = func(map[string]string) (int, string) {
		return http.StatusTooManyRequests, `{"title": "Too Many Requests"}`
	}
	exit, out, errOut := runCLI(t, "audio", "search", "coin", "--all", "--json")
	var e codedJSONError
	oneJSONLine(t, errOut, &e)
	if exit != exitFailure || out != "" || !strings.Contains(e.Error, "HTTP 429") || len(fake.searches) != 3 {
		t.Errorf("rate limited: exit %d, error %q, %d searches", exit, e.Error, len(fake.searches))
	}

	stubHTTPClient(t, &audioClient, nil)
	if got := failureCode(t, exitFailure, "audio", "search", "coin"); got != codeNetworkError {
		t.Errorf("no connection: code %q", got)
	}
}

func TestAudioUsageErrors(t *testing.T) {
	cliProject(t)
	audioStub(t)
	for _, args := range [][]string{
		{"audio"},
		{"audio", "play", "x"},
		{"audio", "search"},
		{"audio", "search", "coin", "--type", "voice"},
		{"audio", "search", "coin", "--limit", "0"},
		{"audio", "search", "coin", "--limit", "101"},
		{"audio", "search", "coin", "--min-seconds", "9", "--max-seconds", "2"},
		{"audio", "check", "not-an-id-or-file"},
	} {
		if got := failureCode(t, exitUsage, args...); got != codeUsage {
			t.Errorf("%v: code %q", args, got)
		}
	}
	if got := failureCode(t, exitFailure, "audio", "check"); got != codeNotAProject {
		t.Errorf("audio check outside a project: code %q", got)
	}
}

// audioCheckProject is a project whose Luau and lock file name sounds in
// every state check tells apart.
func audioCheckProject(t *testing.T) *audioFake {
	t.Helper()
	cliProject(t)
	t.Setenv("ROBLOX_API_KEY", "")
	writeChainToml(t, "[Roblox]\nGroupId = 77\n")
	os.MkdirAll(filepath.Join("client", "ui"), 0755)
	os.MkdirAll("server", 0755)
	os.MkdirAll("notes", 0755)
	os.WriteFile(filepath.Join("client", "Sfx.luau"), []byte(strings.Join([]string{
		`local sounds = {`,
		`	jump = "rbxassetid://100",`,
		`	coin = "rbxassetid://0",`,
		`	hurt = "rbxassetid://200", -- someone else's`,
		`	icon = "rbxassetid://300",`,
		`	boss = "rbxassetid://400",`,
		`}`,
	}, "\n")), 0644)
	os.WriteFile(filepath.Join("client", "ui", "Menu.luau"), []byte(`click.SoundId = "rbxassetid://100"; image.Image = "rbxassetid://900"`), 0644)
	os.WriteFile(filepath.Join("server", "Music.luau"), []byte(`local theme = "rbxassetid://500"`), 0644)
	// Not a synced folder, and not Luau: neither is looked at.
	os.WriteFile(filepath.Join("notes", "ids.luau"), []byte(`"rbxassetid://666"`), 0644)
	os.WriteFile(filepath.Join("client", "readme.md"), []byte(`rbxassetid://667`), 0644)
	lock := assetLock{
		"sfx/hit.ogg":   {ID: "600", Hash: "h", Type: "Audio"},
		"sfx/new.ogg":   {ID: "700", Hash: "h", Type: "Audio"},
		"ui/icon.png":   {ID: "900", Hash: "h", Type: "Image"},
		"models/a.rbxm": {ID: "901", Hash: "h", Type: "Model"},
	}
	if err := lock.save(assetLockName); err != nil {
		t.Fatal(err)
	}

	fake := audioStub(t)
	fake.store["100"] = audioStoreJSON(100, "Jump", "SoundEffect", "ProSoundEffects", 7462895450, 1, audioAssetType)
	fake.store["300"] = audioStoreJSON(300, "Icon", "", "somebody", 5, 0, 13)
	fake.cloud["400"] = `{"assetType": "Audio", "assetId": "400", "displayName": "Boss", "state": "Active", "creationContext": {"creator": {"groupId": "77"}}, "moderationResult": {"moderationState": "Approved"}}`
	fake.cloud["500"] = `{"assetType": "Audio", "displayName": "Theme", "creationContext": {"creator": {"userId": "5"}}, "moderationResult": {"moderationState": "Approved"}}`
	fake.cloud["600"] = `{"assetType": "Audio", "displayName": "Hit", "creationContext": {"creator": {"groupId": 77}}, "moderationResult": {"moderationState": "Rejected"}}`
	fake.cloud["700"] = `{"assetType": "Audio", "displayName": "New", "creationContext": {"creator": {"groupId": "77"}}, "moderationResult": {"moderationState": "Reviewing"}}`
	return fake
}

func TestAudioCheckProject(t *testing.T) {
	fake := audioCheckProject(t)

	exit, out, errOut := runCLI(t, "audio", "check", "--api-key", "test-key", "--json")
	var res audioCheckResult
	oneJSONLine(t, out, &res)
	if exit != exitFailure || errOut != "" || res.Code != codeAudioCheckFailed {
		t.Errorf("exit %d, code %q, stderr %q", exit, res.Code, errOut)
	}
	// 300 is an image on the Creator Store; 900 and 901 the lock file knows.
	if res.OK != 3 || res.Failed != 4 || res.Skipped != 1 || len(res.Sounds) != 7 {
		t.Errorf("ok %d, failed %d, skipped %d of %d: %s", res.OK, res.Failed, res.Skipped, len(res.Sounds), out)
	}
	byID := map[string]audioCheckEntry{}
	for _, s := range res.Sounds {
		byID[s.ID] = s
		if s.Asset != "rbxassetid://"+s.ID || (s.Status == audioOK && s.Access == "") || (s.Status != audioOK && s.Problem == "") {
			t.Errorf("entry %+v", s)
		}
	}
	for id, want := range map[string]audioCheckEntry{
		"100": {Status: audioOK, Access: "public", Title: "Jump", Creator: "ProSoundEffects"},
		"0":   {Status: audioEmpty},
		"200": {Status: audioPrivate},
		"400": {Status: audioOK, Access: "owned", Title: "Boss", Creator: "group 77"},
		"500": {Status: audioOK, Access: "owned", Title: "Theme", Creator: "user 5"},
		"600": {Status: audioModerated, Access: "owned", Title: "Hit", Creator: "group 77"},
		"700": {Status: audioModerated, Access: "owned", Title: "New", Creator: "group 77"},
	} {
		got, ok := byID[id]
		if !ok || got.Status != want.Status || got.Access != want.Access || got.Title != want.Title || got.Creator != want.Creator {
			t.Errorf("%s: %+v, want %+v", id, got, want)
		}
	}
	if got := strings.Join(byID["100"].Files, " "); got != "client/Sfx.luau:2 client/ui/Menu.luau:1" {
		t.Errorf("files of 100: %q", got)
	}
	if got := strings.Join(byID["600"].Files, " "); got != "assets/sfx/hit.ogg" {
		t.Errorf("files of 600: %q", got)
	}
	if byID["100"].Type != "sfx" || byID["100"].Seconds != 1 || byID["600"].Moderation != "Rejected" || byID["700"].Moderation != "Reviewing" {
		t.Errorf("entries %+v, %+v, %+v", byID["100"], byID["600"], byID["700"])
	}
	// An upload owned by someone other than [Roblox] passes, with a note.
	if p := byID["500"].Problem; !strings.Contains(p, "owned by user 5") || !strings.Contains(p, "group 77") || byID["400"].Problem != "" {
		t.Errorf("owner note: %q, %q", p, byID["400"].Problem)
	}

	// The key goes to Open Cloud only, never to the Creator Store.
	for _, p := range fake.keyed {
		if !strings.HasPrefix(p, "/assets/v1/assets/") {
			t.Errorf("the API key was sent to %s", p)
		}
	}
	if len(fake.keyed) != 5 { // 200, 400, 500, 600, 700
		t.Errorf("keyed requests: %q", fake.keyed)
	}
	if strings.Contains(out, "test-key") {
		t.Errorf("the key was printed: %s", out)
	}
}

func TestAudioCheckWithoutAKey(t *testing.T) {
	audioCheckProject(t)
	exit, out, _ := runCLI(t, "audio", "check", "--json")
	var res audioCheckResult
	oneJSONLine(t, out, &res)
	if exit != exitFailure || res.OK != 1 || res.Failed != 6 {
		t.Errorf("exit %d: %s", exit, out)
	}
	for _, s := range res.Sounds {
		want := audioUnverified
		switch s.ID {
		case "100":
			want = audioOK
		case "0":
			want = audioEmpty
		}
		if s.Status != want {
			t.Errorf("%s: status %q, want %q", s.ID, s.Status, want)
		}
		if s.Status == audioUnverified && !strings.Contains(s.Problem, "chainlink login-cloud") {
			t.Errorf("%s: problem %q", s.ID, s.Problem)
		}
	}

	// A key Roblox refuses is not a verdict on the sounds.
	_, out, _ = runCLI(t, "audio", "check", "400", "--api-key", "stale", "--json")
	res = audioCheckResult{}
	oneJSONLine(t, out, &res)
	if len(res.Sounds) != 1 || res.Sounds[0].Status != audioCheckError || !strings.Contains(res.Sounds[0].Problem, "chainlink whoami") {
		t.Errorf("refused key: %s", out)
	}
}

func TestAudioCheckArguments(t *testing.T) {
	fake := audioCheckProject(t)

	// IDs that all load: exit 0, no code.
	exit, out, _ := runCLI(t, "audio", "check", "100", "rbxassetid://400", "0100", "--api-key", "test-key", "--json")
	var res audioCheckResult
	oneJSONLine(t, out, &res)
	if exit != exitOK || res.Code != "" || res.OK != 2 || res.Failed != 0 || len(res.Sounds) != 2 || len(res.Sounds[0].Files) != 0 {
		t.Errorf("exit %d: %s", exit, out)
	}

	// An ID passed by hand is expected to be audio.
	exit, out, _ = runCLI(t, "audio", "check", "300", "--json")
	res = audioCheckResult{}
	oneJSONLine(t, out, &res)
	if exit != exitFailure || res.Skipped != 0 || len(res.Sounds) != 1 || res.Sounds[0].Status != audioNotAudio {
		t.Errorf("an image: exit %d: %s", exit, out)
	}

	// A file or folder is searched instead of the project.
	fake.lookups = nil
	exit, out, _ = runCLI(t, "audio", "check", filepath.Join("notes", "ids.luau"), "server", "--api-key", "test-key", "--json")
	res = audioCheckResult{}
	oneJSONLine(t, out, &res)
	var ids []string
	for _, s := range res.Sounds {
		ids = append(ids, s.ID+"="+s.Status)
	}
	if got := strings.Join(ids, " "); exit != exitFailure || got != "666=private 500=ok" {
		t.Errorf("paths: exit %d, %q", exit, got)
	}

	// A project with no sounds passes.
	os.RemoveAll("client")
	os.RemoveAll("server")
	os.Remove(assetLockName)
	exit, out, _ = runCLI(t, "audio", "check", "--json")
	res = audioCheckResult{}
	oneJSONLine(t, out, &res)
	if exit != exitOK || res.Sounds == nil || len(res.Sounds) != 0 || res.Code != "" {
		t.Errorf("no sounds: exit %d: %s", exit, out)
	}
}

func TestAudioCheckLookupFailures(t *testing.T) {
	cliProject(t)
	t.Setenv("ROBLOX_API_KEY", "")
	stubHTTPClient(t, &audioClient, nil)
	exit, out, _ := runCLI(t, "audio", "check", "100", "--json")
	var res audioCheckResult
	oneJSONLine(t, out, &res)
	if exit != exitFailure || len(res.Sounds) != 1 || res.Sounds[0].Status != audioCheckError {
		t.Errorf("no connection: exit %d: %s", exit, out)
	}

	// 429 is asked again, and the answer that follows counts.
	calls := 0
	old := audioRetryWait
	audioRetryWait = time.Millisecond
	t.Cleanup(func() { audioRetryWait = old })
	stubHTTPClient(t, &audioClient, func(r *http.Request) (int, string) {
		calls++
		if calls == 1 {
			return http.StatusTooManyRequests, ""
		}
		return http.StatusOK, audioStoreJSON(100, "Jump", "SoundEffect", "ProSoundEffects", 7462895450, 1, audioAssetType)
	})
	exit, out, _ = runCLI(t, "audio", "check", "100", "--json")
	res = audioCheckResult{}
	oneJSONLine(t, out, &res)
	if exit != exitOK || calls != 2 || res.OK != 1 {
		t.Errorf("after a 429: exit %d, %d calls: %s", exit, calls, out)
	}
}

func TestParseAudioID(t *testing.T) {
	for arg, want := range map[string]string{
		"123":                 "123",
		"rbxassetid://123":    "123",
		"0":                   "0",
		"rbxassetid://0000":   "0",
		"007":                 "7",
		"":                    "",
		"rbxassetid://":       "",
		"12a":                 "",
		"-5":                  "",
		"client/Sfx.luau":     "",
		"rbxassetid://1 2":    "",
		strconv.Itoa(1 << 40): strconv.Itoa(1 << 40),
	} {
		got, ok := parseAudioID(arg)
		if got != want || ok != (want != "") {
			t.Errorf("parseAudioID(%q) = %q, %v", arg, got, ok)
		}
	}
}

// The licensed accounts are an interface of sorts: a hit's "licensed" field
// and the default search depend on them.
func TestLicensedCreatorsCoverBothTypes(t *testing.T) {
	sfx, music := 0, 0
	seen := map[int64]bool{}
	for _, c := range licensedCreators {
		if c.ID <= 0 || c.Name == "" || seen[c.ID] || (!c.SFX && !c.Music) {
			t.Errorf("licensed creator %+v", c)
		}
		seen[c.ID] = true
		if c.SFX {
			sfx++
		}
		if c.Music {
			music++
		}
	}
	if sfx == 0 || music == 0 {
		t.Errorf("%d accounts with sound effects, %d with music", sfx, music)
	}
	data, _ := json.Marshal(audioHitOf(storeAsset{}))
	if !strings.Contains(string(data), `"licensed":false`) {
		t.Errorf("hit JSON %s", data)
	}
}
