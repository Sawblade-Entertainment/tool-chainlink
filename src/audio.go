package main

// `chainlink audio`: find sounds on Roblox's Creator Store and check that the
// sound IDs a project uses can load.
//
//	chainlink audio search coin pickup --type sfx
//	chainlink audio check
//
// Search needs no key: the Creator Store answers anyone. By default it looks
// only in the catalogs Roblox licenses for use in any experience. Check asks
// the Creator Store about each ID, and for the ones that are not there (the
// project's own uploads) it asks Open Cloud with the saved key.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// creatorStoreAPI is the base URL of the Creator Store's search and asset
// details (the toolbox service). It is a variable so tests can point it at a
// local server.
var creatorStoreAPI = robloxAPI

// audioClient talks to the Creator Store and, for check, to Open Cloud.
var audioClient = &http.Client{Timeout: 30 * time.Second}

// audioRetryWait is how long to wait before asking again after HTTP 429.
var audioRetryWait = 2 * time.Second

// audioAssetType is the Creator Store's type ID for audio.
const audioAssetType = 3

// licensedCreator is an account that Roblox's licensed audio is uploaded
// under. Everything these accounts publish may be used in any experience.
type licensedCreator struct {
	ID         int64
	Name       string
	SFX, Music bool // what the account publishes
}

// licensedCreators is who `audio search` asks by default. The Creator Store
// has no "licensed only" filter, so the search runs once per account.
var licensedCreators = []licensedCreator{
	{7462895450, "ProSoundEffects", true, false},
	{7462718749, "APMOfficial", true, true},
	{7135127272, "DistrokidOfficial", false, true},
	{1750384777, "Monstercat", false, true},
	{11975867843, "SymphonicDistro", false, true},
}

func isLicensedCreator(id int64) bool {
	return slices.ContainsFunc(licensedCreators, func(c licensedCreator) bool { return c.ID == id })
}

// storeAsset is one asset as the Creator Store describes it.
type storeAsset struct {
	Creator struct {
		UserID  int64  `json:"userId"`
		GroupID int64  `json:"groupId"`
		Name    string `json:"name"`
	} `json:"creator"`
	Asset struct {
		ID              int64  `json:"id"`
		Name            string `json:"name"`
		Title           string `json:"title"`
		AssetTypeID     int    `json:"assetTypeId"`
		DurationSeconds int    `json:"durationSeconds"`
		AudioType       string `json:"audioType"` // "Music" or "SoundEffect"
		Artist          string `json:"artist"`
		Album           string `json:"album"`
		Genre           string `json:"genre"`
		Category        string `json:"category"`
		Subcategory     string `json:"subcategory"`
	} `json:"asset"`
}

func (a storeAsset) title() string {
	if t := strings.TrimSpace(a.Asset.Title); t != "" {
		return t
	}
	return strings.TrimSpace(a.Asset.Name)
}

// kind is "sfx" or "music", the words `audio search --type` takes.
func (a storeAsset) kind() string {
	switch a.Asset.AudioType {
	case "Music":
		return "music"
	case "SoundEffect":
		return "sfx"
	}
	return ""
}

// audioGet GETs a URL and returns the status and body. After HTTP 429 it
// waits and asks again, twice. key may be empty.
func audioGet(rawURL, key string) (int, []byte, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest("GET", rawURL, nil)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Accept", "application/json")
		if key != "" {
			req.Header.Set("x-api-key", key)
		}
		resp, err := audioClient.Do(req)
		if err != nil {
			return 0, nil, withCode(codeNetworkError, err)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return 0, nil, withCode(codeNetworkError, err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 2 {
			time.Sleep(audioRetryWait)
			continue
		}
		return resp.StatusCode, data, nil
	}
}

// ---------- audio search ----------

// audioHit is one sound in `chainlink audio search --json`.
type audioHit struct {
	ID          string `json:"id"`
	Asset       string `json:"asset"` // "rbxassetid://<id>", what Sound.SoundId takes
	Title       string `json:"title"`
	Type        string `json:"type,omitempty"` // "sfx" or "music"
	Seconds     int    `json:"seconds"`        // whole seconds; 0 is shorter than one
	Artist      string `json:"artist,omitempty"`
	Album       string `json:"album,omitempty"`
	Genre       string `json:"genre,omitempty"`
	Category    string `json:"category,omitempty"`
	Subcategory string `json:"subcategory,omitempty"`
	Creator     string `json:"creator"`
	CreatorID   int64  `json:"creator_id,omitempty"`
	// Licensed is whether the uploader is one of the accounts Roblox's
	// licensed catalogs are published under.
	Licensed bool `json:"licensed"`
}

// audioSearchResult is what `chainlink audio search --json` prints.
type audioSearchResult struct {
	Query string `json:"query"`
	// Licensed is whether the search was limited to Roblox's licensed
	// catalogs (false with --all or --creator).
	Licensed bool       `json:"licensed"`
	Results  []audioHit `json:"results"`
	Total    int64      `json:"total"` // how many sounds the Creator Store has for the query
}

func audioHitOf(a storeAsset) audioHit {
	creatorID := a.Creator.UserID
	return audioHit{
		ID:          strconv.FormatInt(a.Asset.ID, 10),
		Asset:       "rbxassetid://" + strconv.FormatInt(a.Asset.ID, 10),
		Title:       a.title(),
		Type:        a.kind(),
		Seconds:     a.Asset.DurationSeconds,
		Artist:      a.Asset.Artist,
		Album:       a.Asset.Album,
		Genre:       a.Asset.Genre,
		Category:    a.Asset.Category,
		Subcategory: a.Asset.Subcategory,
		Creator:     a.Creator.Name,
		CreatorID:   creatorID,
		Licensed:    isLicensedCreator(creatorID),
	}
}

// audioQuery is one search of the Creator Store's audio.
type audioQuery struct {
	Text       string
	Type       string // "", "sfx" or "music"
	MinSeconds int
	MaxSeconds int
	Creator    int64 // only this uploader; 0 for anyone
	Limit      int
}

// searchStoreAudio runs q and returns its sounds and how many there are in all.
func searchStoreAudio(q audioQuery) ([]storeAsset, int64, error) {
	v := url.Values{}
	v.Set("searchCategoryType", "Audio")
	v.Set("query", q.Text)
	v.Set("maxPageSize", strconv.Itoa(q.Limit))
	switch q.Type {
	case "sfx":
		v.Set("audioTypes", "SoundEffect")
	case "music":
		v.Set("audioTypes", "Music")
	}
	if q.MinSeconds > 0 {
		v.Set("audioMinDurationSeconds", strconv.Itoa(q.MinSeconds))
	}
	if q.MaxSeconds > 0 {
		v.Set("audioMaxDurationSeconds", strconv.Itoa(q.MaxSeconds))
	}
	if q.Creator > 0 {
		v.Set("userId", strconv.FormatInt(q.Creator, 10))
	}
	status, data, err := audioGet(creatorStoreAPI+"/toolbox-service/v2/assets:search?"+v.Encode(), "")
	if err != nil {
		return nil, 0, err
	}
	if status != http.StatusOK {
		return nil, 0, storeStatusError("searching the Creator Store", status, data)
	}
	var page struct {
		Assets []storeAsset `json:"creatorStoreAssets"`
		Total  int64        `json:"totalResults"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, 0, fmt.Errorf("malformed answer from the Creator Store: %w", err)
	}
	return page.Assets, page.Total, nil
}

// storeStatusError is the error for a Creator Store answer other than 200.
func storeStatusError(doing string, status int, body []byte) error {
	var problem struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	json.Unmarshal(body, &problem)
	msg := strings.TrimSpace(problem.Detail)
	if msg == "" {
		msg = strings.TrimSpace(problem.Title)
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	if status == http.StatusTooManyRequests {
		msg = "Roblox is limiting requests from this address; wait a minute and run the command again"
	}
	return fmt.Errorf("%s: HTTP %d %s", doing, status, msg)
}

// searchAudio answers q. With licensed it asks once per licensed account that
// publishes q's type, at the same time, and takes turns among their results
// so each account's best matches come first.
func searchAudio(q audioQuery, licensed bool) ([]audioHit, int64, error) {
	if !licensed {
		assets, total, err := searchStoreAudio(q)
		if err != nil {
			return nil, 0, err
		}
		hits := []audioHit{}
		for _, a := range assets {
			hits = append(hits, audioHitOf(a))
		}
		return hits, total, nil
	}

	var creators []licensedCreator
	for _, c := range licensedCreators {
		if (q.Type != "music" && c.SFX) || (q.Type != "sfx" && c.Music) {
			creators = append(creators, c)
		}
	}
	type answer struct {
		assets []storeAsset
		total  int64
		err    error
	}
	answers := make([]answer, len(creators))
	var wg sync.WaitGroup
	for i, c := range creators {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cq := q
			cq.Creator = c.ID
			a := &answers[i]
			a.assets, a.total, a.err = searchStoreAudio(cq)
		}()
	}
	wg.Wait()

	var total int64
	var firstErr error
	failed := 0
	for i, a := range answers {
		if a.err != nil {
			failed++
			if firstErr == nil {
				firstErr = a.err
			}
			warnf("searching %s's sounds: %v", creators[i].Name, a.err)
			continue
		}
		total += a.total
	}
	if failed == len(answers) && firstErr != nil {
		return nil, 0, firstErr
	}

	hits := []audioHit{}
	seen := map[int64]bool{}
	for rank := 0; len(hits) < q.Limit; rank++ {
		more := false
		for _, a := range answers {
			if rank >= len(a.assets) {
				continue
			}
			more = true
			asset := a.assets[rank]
			if seen[asset.Asset.ID] || len(hits) >= q.Limit {
				continue
			}
			seen[asset.Asset.ID] = true
			hits = append(hits, audioHitOf(asset))
		}
		if !more {
			break
		}
	}
	return hits, total, nil
}

func runAudioSearch(fs *cmdFlags, q audioQuery, all bool) error {
	if strings.TrimSpace(q.Text) == "" {
		return fs.Usagef("search needs something to look for, such as: chainlink audio search coin pickup --type sfx")
	}
	switch q.Type {
	case "", "sfx", "music":
	default:
		return fs.Usagef("--type is sfx or music, got %q", q.Type)
	}
	if q.Limit < 1 || q.Limit > 100 {
		return fs.Usagef("--limit is 1 to 100, got %d", q.Limit)
	}
	if q.MinSeconds < 0 || q.MaxSeconds < 0 || (q.MaxSeconds > 0 && q.MinSeconds > q.MaxSeconds) {
		return fs.Usagef("--min-seconds and --max-seconds must be 0 or more, with the minimum no larger than the maximum")
	}
	if q.Creator < 0 {
		return fs.Usagef("--creator takes a Roblox user ID, got %d", q.Creator)
	}

	licensed := !all && q.Creator == 0
	hits, total, err := searchAudio(q, licensed)
	if err != nil {
		return err
	}
	res := audioSearchResult{Query: q.Text, Licensed: licensed, Results: hits, Total: total}
	if jsonMode {
		return emitResult(res)
	}
	printAudioSearch(uiOut, res)
	return nil
}

func printAudioSearch(w io.Writer, res audioSearchResult) {
	if len(res.Results) == 0 {
		fmt.Fprintf(w, "No sounds found for %q", res.Query)
		if res.Licensed {
			fmt.Fprint(w, " in the licensed catalogs; --all searches everything on the Creator Store")
		}
		fmt.Fprintln(w)
		return
	}
	idWidth := 0
	for _, h := range res.Results {
		idWidth = max(idWidth, len(h.Asset))
	}
	for _, h := range res.Results {
		length := fmt.Sprintf("%ds", h.Seconds)
		if h.Seconds == 0 {
			length = "<1s"
		}
		about := []string{h.Type}
		for _, s := range []string{h.Category, h.Subcategory, h.Genre, h.Artist} {
			if s != "" && !slices.Contains(about, s) && s != h.Creator {
				about = append(about, s)
			}
		}
		about = append(about, h.Creator)
		about = slices.DeleteFunc(about, func(s string) bool { return s == "" })
		fmt.Fprintf(w, "%s  %5s  %s  %s\n", cyan(fmt.Sprintf("%-*s", idWidth, h.Asset)), length, h.Title, dim("("+strings.Join(about, ", ")+")"))
	}
	scope := "the Creator Store"
	if res.Licensed {
		scope = "Roblox's licensed catalogs"
	}
	fmt.Fprintln(w, dim(fmt.Sprintf("%d of %d in %s", len(res.Results), res.Total, scope)))
}

// ---------- audio check ----------

// Statuses of a sound in `chainlink audio check`. Only audioOK passes.
const (
	audioOK         = "ok"
	audioEmpty      = "empty"      // the ID is 0: a placeholder nobody filled in
	audioNotAudio   = "not-audio"  // the ID is another kind of asset
	audioPrivate    = "private"    // not on the Creator Store, and the key can't read it
	audioModerated  = "moderated"  // an upload Roblox has not approved, or that is archived
	audioUnverified = "unverified" // not on the Creator Store, and there is no key to look further
	audioCheckError = "error"      // the lookup failed
)

// audioCheckEntry is one sound ID in `chainlink audio check --json`.
type audioCheckEntry struct {
	ID     string `json:"id"`
	Asset  string `json:"asset"` // "rbxassetid://<id>"
	Status string `json:"status"`
	// Access is how the sound is reachable, when that is known: "public" (on
	// the Creator Store, so any experience may play it) or "owned" (an upload
	// the API key's owner can read; it plays in experiences of the same
	// creator). Every ok sound has one.
	Access     string `json:"access,omitempty"`
	Title      string `json:"title,omitempty"`
	Type       string `json:"type,omitempty"` // "sfx" or "music", for public sounds
	Seconds    int    `json:"seconds,omitempty"`
	Creator    string `json:"creator,omitempty"`
	Moderation string `json:"moderation,omitempty"` // of an owned upload: Approved, Reviewing or Rejected
	// Files are where the ID was found, as "path:line", or the file in
	// assets/ it was uploaded from. Empty for an ID passed as an argument.
	Files   []string `json:"files,omitempty"`
	Problem string   `json:"problem,omitempty"` // why the status is not ok
}

// audioCheckResult is what `chainlink audio check --json` prints.
type audioCheckResult struct {
	Sounds []audioCheckEntry `json:"sounds"`
	OK     int               `json:"ok"`
	Failed int               `json:"failed"`
	// Skipped counts IDs found in the project that are other kinds of asset
	// (images, meshes, animations): they are not listed.
	Skipped int `json:"skipped"`
	// Code is audio-check-failed when a sound failed (the command exits 1).
	Code errorCode `json:"code,omitempty"`
}

// errAudioCheckFailed makes `chainlink audio check` exit 1 without an
// "error:" line: its result, already printed, lists the failures.
var errAudioCheckFailed = errors.New("audio check found problems")

// audioRef is a sound ID to check and where it came from.
type audioRef struct {
	ID       string
	Files    []string
	Explicit bool // passed as an argument, so it is expected to be audio
}

var assetIDPattern = regexp.MustCompile(`rbxassetid://(\d+)`)

// parseAudioID reads an ID argument: digits, or rbxassetid://<digits>.
func parseAudioID(arg string) (string, bool) {
	id := strings.TrimPrefix(arg, "rbxassetid://")
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return "", false
	}
	if trimmed := strings.TrimLeft(id, "0"); trimmed != "" {
		return trimmed, true
	}
	return "0", true
}

// audioRefs collects every rbxassetid:// in the Luau files under paths.
type audioRefs struct {
	order []string
	byID  map[string]*audioRef
}

func (r *audioRefs) add(id, file string, explicit bool) {
	if r.byID == nil {
		r.byID = map[string]*audioRef{}
	}
	ref := r.byID[id]
	if ref == nil {
		ref = &audioRef{ID: id}
		r.byID[id] = ref
		r.order = append(r.order, id)
	}
	ref.Explicit = ref.Explicit || explicit
	if file != "" && !slices.Contains(ref.Files, file) {
		ref.Files = append(ref.Files, file)
	}
}

func (r *audioRefs) list() []audioRef {
	out := make([]audioRef, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, *r.byID[id])
	}
	return out
}

// scanFile adds the IDs in one Luau file.
func (r *audioRefs) scanFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	shown := filepath.ToSlash(path)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	for line := 1; sc.Scan(); line++ {
		for _, m := range assetIDPattern.FindAllStringSubmatch(sc.Text(), -1) {
			if id, ok := parseAudioID(m[1]); ok {
				r.add(id, shown+":"+strconv.Itoa(line), false)
			}
		}
	}
	return sc.Err()
}

// scan adds the IDs in a Luau file, or in every Luau file under a folder.
func (r *audioRefs) scan(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return r.scanFile(path)
	}
	return filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != path && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if ext := strings.ToLower(filepath.Ext(p)); ext == ".luau" || ext == ".lua" {
			return r.scanFile(p)
		}
		return nil
	})
}

// projectAudioRefs finds the sound IDs of the project in the working
// directory: every rbxassetid:// in the Luau of its synced folders, and the
// audio that `chainlink assets` uploaded. IDs the lock file knows as another
// kind of asset are left out.
func projectAudioRefs() ([]audioRef, error) {
	var refs audioRefs
	for _, root := range loadConfig().Roots {
		if !dirExists(root.Dir) {
			continue
		}
		if err := refs.scan(root.Dir); err != nil {
			return nil, err
		}
	}
	lock, err := readAssetLock(assetLockName)
	if err != nil {
		return nil, err
	}
	notAudio := map[string]bool{}
	for _, rel := range slices.Sorted(maps.Keys(lock)) {
		entry := lock[rel]
		id, ok := parseAudioID(entry.ID)
		if !ok {
			continue
		}
		if entry.Type == "Audio" {
			refs.add(id, assetsDir+"/"+rel, false)
		} else {
			notAudio[id] = true
		}
	}
	return slices.DeleteFunc(refs.list(), func(r audioRef) bool { return notAudio[r.ID] }), nil
}

// audioChecker looks sound IDs up. key and creator may be empty.
type audioChecker struct {
	key     string       // Open Cloud API key, for uploads that are not on the Creator Store
	creator RobloxConfig // the project's [Roblox] creator, to compare an upload's owner with
}

// cloudAssetInfo is what Open Cloud says about an asset the key can read.
type cloudAssetInfo struct {
	AssetType       string `json:"assetType"`
	DisplayName     string `json:"displayName"`
	State           string `json:"state"`
	CreationContext struct {
		Creator struct {
			UserID  cloudID `json:"userId"`
			GroupID cloudID `json:"groupId"`
		} `json:"creator"`
	} `json:"creationContext"`
	ModerationResult struct {
		ModerationState string `json:"moderationState"`
	} `json:"moderationResult"`
}

// check looks one ID up. skip is true for an ID from the project's source
// that turned out to be another kind of asset.
func (c audioChecker) check(ref audioRef) (entry audioCheckEntry, skip bool) {
	entry = audioCheckEntry{ID: ref.ID, Asset: "rbxassetid://" + ref.ID, Files: ref.Files}
	fail := func(status, format string, a ...any) (audioCheckEntry, bool) {
		entry.Status, entry.Problem = status, fmt.Sprintf(format, a...)
		return entry, false
	}
	notAudio := func(kind string) (audioCheckEntry, bool) {
		if !ref.Explicit {
			return entry, true
		}
		return fail(audioNotAudio, "this is %s, not audio", kind)
	}
	if ref.ID == "0" {
		return fail(audioEmpty, "the ID is 0: a placeholder that plays nothing. Find a sound with 'chainlink audio search', or add a file to assets/ and use the asset macro")
	}

	status, data, err := audioGet(creatorStoreAPI+"/toolbox-service/v2/assets/"+ref.ID, "")
	switch {
	case err != nil:
		return fail(audioCheckError, "could not ask the Creator Store: %v", err)
	case status == http.StatusOK:
		var a storeAsset
		if err := json.Unmarshal(data, &a); err != nil {
			return fail(audioCheckError, "malformed answer from the Creator Store: %v", err)
		}
		if a.Asset.AssetTypeID != audioAssetType {
			return notAudio(fmt.Sprintf("another kind of asset (type %d)", a.Asset.AssetTypeID))
		}
		entry.Status, entry.Access = audioOK, "public"
		entry.Title, entry.Type, entry.Seconds, entry.Creator = a.title(), a.kind(), a.Asset.DurationSeconds, a.Creator.Name
		return entry, false
	case status != http.StatusNotFound && status != http.StatusForbidden:
		return fail(audioCheckError, "%v", storeStatusError("asking the Creator Store", status, data))
	}

	// Not on the Creator Store: an upload that only its owner, and whoever
	// the owner shared it with, can load.
	if c.key == "" {
		return fail(audioUnverified, "not on the Creator Store, so it only loads for its owner and the experiences it is shared with. Save an Open Cloud key with 'chainlink login-cloud' so check can look at your own uploads")
	}
	status, data, err = audioGet(robloxAPI+"/assets/v1/assets/"+ref.ID, c.key)
	switch {
	case err != nil:
		return fail(audioCheckError, "could not ask Open Cloud: %v", err)
	case status == http.StatusUnauthorized:
		return fail(audioCheckError, "Roblox refused the Open Cloud API key (HTTP 401): 'chainlink whoami' says what is wrong with it")
	case status != http.StatusOK:
		return fail(audioPrivate, "not on the Creator Store, and your Open Cloud key can't read it (HTTP %d): it is someone else's private upload, a deleted asset, or the key lacks asset:read for its owner. It loads only if its owner shares it with the experience", status)
	}
	var info cloudAssetInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return fail(audioCheckError, "malformed answer from Open Cloud: %v", err)
	}
	if info.AssetType != "" && !strings.EqualFold(info.AssetType, "Audio") {
		return notAudio("a " + info.AssetType)
	}
	entry.Access, entry.Title = "owned", info.DisplayName
	entry.Moderation = info.ModerationResult.ModerationState
	owner := info.CreationContext.Creator
	switch {
	case owner.GroupID != "":
		entry.Creator = "group " + string(owner.GroupID)
	case owner.UserID != "":
		entry.Creator = "user " + string(owner.UserID)
	}
	switch {
	case strings.EqualFold(info.State, "Archived"):
		return fail(audioModerated, "the asset is archived, so it does not load")
	case strings.EqualFold(entry.Moderation, "Rejected"):
		return fail(audioModerated, "Roblox's moderation rejected this upload, so it does not load")
	case entry.Moderation != "" && !strings.EqualFold(entry.Moderation, "Approved"):
		return fail(audioModerated, "Roblox's moderation has not approved this upload yet (%s): it is silent until then", entry.Moderation)
	}
	entry.Status = audioOK
	if want := c.projectCreator(); want != "" && entry.Creator != "" && want != entry.Creator {
		entry.Problem = fmt.Sprintf("owned by %s, but [Roblox] in chain.toml names %s: it plays only in that owner's experiences unless it is shared", entry.Creator, want)
	}
	return entry, false
}

// projectCreator is the [Roblox] creator of chain.toml as "group 1" or
// "user 1", or "" if none is set.
func (c audioChecker) projectCreator() string {
	switch {
	case c.creator.GroupId > 0:
		return "group " + strconv.FormatInt(c.creator.GroupId, 10)
	case c.creator.UserId > 0:
		return "user " + strconv.FormatInt(c.creator.UserId, 10)
	}
	return ""
}

func runAudioCheck(fs *cmdFlags, args []string, keyFlag string) error {
	var refs []audioRef
	if len(args) == 0 {
		if !fileExists(chainTomlName) {
			return codedf(codeNotAProject, "no %s here: run chainlink audio check in the project folder, or pass the IDs to check", chainTomlName)
		}
		var err error
		if refs, err = projectAudioRefs(); err != nil {
			return err
		}
	} else {
		var collected audioRefs
		for _, arg := range args {
			if id, ok := parseAudioID(arg); ok {
				collected.add(id, "", true)
				continue
			}
			if _, err := os.Stat(arg); err != nil {
				return fs.Usagef("%s is not an asset ID (digits or rbxassetid://<digits>) or a file or folder to look for IDs in", arg)
			}
			if err := collected.scan(arg); err != nil {
				return err
			}
		}
		refs = collected.list()
	}

	key, _ := cloudKeySource(keyFlag)
	rcfg, err := loadRobloxConfig()
	if err != nil {
		return err
	}
	checker := audioChecker{key: key, creator: rcfg}

	res := audioCheckResult{Sounds: []audioCheckEntry{}}
	for _, ref := range refs {
		entry, skip := checker.check(ref)
		if skip {
			res.Skipped++
			continue
		}
		if entry.Status == audioOK {
			res.OK++
		} else {
			res.Failed++
		}
		res.Sounds = append(res.Sounds, entry)
		if !jsonMode {
			printAudioCheckEntry(uiOut, entry)
		}
	}
	if res.Failed > 0 {
		res.Code = codeAudioCheckFailed
	}

	if jsonMode {
		if err := emitResult(res); err != nil {
			return err
		}
	} else {
		summary := fmt.Sprintf("%d ok, %d failed", res.OK, res.Failed)
		if res.Skipped > 0 {
			summary += fmt.Sprintf(", %d other asset(s) skipped", res.Skipped)
		}
		if len(refs) == 0 {
			summary = "no rbxassetid:// IDs found in the project's Luau, and no audio in " + assetLockName
		}
		color := sgrGreen
		if res.Failed > 0 {
			color = sgrRed
		}
		status("Finished", color, "%s", summary)
		if res.OK > 0 {
			hintf("ok means Roblox would serve the sound; hear it in a Studio play test before shipping")
		}
	}
	if res.Failed > 0 {
		return errAudioCheckFailed
	}
	return nil
}

func printAudioCheckEntry(w io.Writer, e audioCheckEntry) {
	where := ""
	if len(e.Files) > 0 {
		where = "  " + dim(e.Files[0])
		if len(e.Files) > 1 {
			where += dim(fmt.Sprintf(" (+%d)", len(e.Files)-1))
		}
	}
	if e.Status == audioOK {
		about := []string{e.Access}
		if e.Creator != "" {
			about = append(about, e.Creator)
		}
		if e.Access == "public" {
			if e.Seconds == 0 {
				about = append(about, "<1s")
			} else {
				about = append(about, fmt.Sprintf("%ds", e.Seconds))
			}
		}
		fmt.Fprintf(w, "%s %s  %s %s%s\n", statusVerb(colorOut, "ok", sgrGreen), e.Asset, e.Title, dim("("+strings.Join(about, ", ")+")"), where)
		if e.Problem != "" {
			hintf("%s", e.Problem)
		}
		return
	}
	fmt.Fprintf(w, "%s %s%s\n", statusVerb(colorOut, e.Status, sgrRed), e.Asset, where)
	hintf("%s", e.Problem)
}

// ---------- the command ----------

func handleAudio(args []string) error {
	fs := newFlags("audio", "search <words> [--type sfx|music] | check [ids or files]")
	typ := fs.String("type", "", "search: only sound effects (sfx) or only music (music)")
	limit := fs.Int("limit", 20, "search: how many sounds to list, 1 to 100")
	minSeconds := fs.Int("min-seconds", 0, "search: only sounds at least this long")
	maxSeconds := fs.Int("max-seconds", 0, "search: only sounds at most this long")
	all := fs.Bool("all", false, "search: everything on the Creator Store, not only the catalogs Roblox licenses (ProSoundEffects, APM, DistroKid, Monstercat, Symphonic)")
	creator := fs.Int64("creator", 0, "search: only sounds uploaded by this Roblox user ID")
	keyFlag := fs.String("api-key", "", "check: Open Cloud API key for looking at uploads that are not on the Creator Store (overrides ROBLOX_API_KEY and auth.toml)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch fs.Arg(0) {
	case "search":
		return runAudioSearch(fs, audioQuery{
			Text:       strings.Join(fs.Args()[1:], " "),
			Type:       strings.ToLower(*typ),
			MinSeconds: *minSeconds,
			MaxSeconds: *maxSeconds,
			Creator:    *creator,
			Limit:      *limit,
		}, *all)
	case "check":
		return runAudioCheck(fs, fs.Args()[1:], *keyFlag)
	case "":
		return fs.Usagef("expected 'search <words>' or 'check'")
	}
	return fs.Usagef("unknown audio command %q: expected 'search <words>' or 'check'", fs.Arg(0))
}
