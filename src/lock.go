package main

// chain.lock pins what `chainlink install` downloads.
//
// The pieces, and the two rules that tie them together:
//
//   - chain.lock, beside chain.toml, records the SHA-256 of the file each tool
//     (per platform) and package was installed from.
//   - A receipt in ~/.chainlink/receipts records the same for each copy in the
//     global cache, so a cached copy can be checked without downloading it.
//
//  1. Every download made in a project folder is checked against that
//     project's chain.lock before it is unpacked: by install, by the tool
//     proxy's auto-install and by check.
//  2. `chainlink install` makes sure the cached copy of each item was built
//     from the pinned file, downloading it again when it can't tell, and pins
//     whatever chain.lock does not pin yet from the receipt.
//
// The first download of a version is trusted (trust on first use). docs/trust.md
// says what that does and does not defend against.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const (
	// lockFileName is the lock file, in the project folder beside chain.toml.
	lockFileName = "chain.lock"
	// lockFormatVersion is the format this chainlink reads and writes.
	lockFormatVersion = 1
)

const lockHeader = "# Written by `chainlink install`: the SHA-256 of every tool and package download.\n" +
	"# Commit this file. Don't edit it by hand; `chainlink install --repin` pins again.\n"

// lockFile is chain.lock. Tools and packages are keyed by their spec in
// chain.toml ("owner/repo@tag", "scope/name@version"), so renaming an alias
// changes nothing here.
type lockFile struct {
	Version  int                    `toml:"version"`
	Packages map[string]lockPackage `toml:"packages,omitempty"`
	Tools    map[string]lockTool    `toml:"tools,omitempty"`
}

// lockPackage pins a package's zip. URL is where it was downloaded from when
// it was pinned; it is a record only, and nothing is ever downloaded from it.
type lockPackage struct {
	URL    string `toml:"url"`
	SHA256 string `toml:"sha256"`
}

// lockTool pins a tool's release: the tag the spec resolved to (GitHub tags
// often have a 'v' the spec leaves out) and one asset per platform that has
// installed it.
type lockTool struct {
	Tag    string               `toml:"tag"`
	Assets map[string]lockAsset `toml:"assets,omitempty"` // by lockPlatform
}

type lockAsset struct {
	Name   string `toml:"name"`
	SHA256 string `toml:"sha256"`
}

// lockPlatform is the key of this machine's assets in chain.lock, named like
// ChainLink's own release binaries: "darwin-arm64", "windows-amd64".
func lockPlatform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// readLockFile reads a lock file. A missing file is an empty lock.
func readLockFile(path string) (*lockFile, error) {
	l := &lockFile{Version: lockFormatVersion}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := toml.Decode(string(data), l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if l.Version > lockFormatVersion {
		return nil, fmt.Errorf("%s has format version %d, which this chainlink (%s) is too old to read; run 'chainlink update'",
			path, l.Version, chainlinkVersion)
	}
	return l, nil
}

// encode renders the lock file. Tables are sorted by key, so the same pins
// always give the same bytes and a change is a small diff.
func (l *lockFile) encode() []byte {
	var b strings.Builder
	b.WriteString(lockHeader)
	fmt.Fprintf(&b, "version = %d\n", lockFormatVersion)
	for _, spec := range slices.Sorted(maps.Keys(l.Packages)) {
		p := l.Packages[spec]
		fmt.Fprintf(&b, "\n[packages.%s]\nurl = %s\nsha256 = %s\n", tomlString(spec), tomlString(p.URL), tomlString(p.SHA256))
	}
	for _, spec := range slices.Sorted(maps.Keys(l.Tools)) {
		t := l.Tools[spec]
		fmt.Fprintf(&b, "\n[tools.%s]\ntag = %s\n", tomlString(spec), tomlString(t.Tag))
		for _, platform := range slices.Sorted(maps.Keys(t.Assets)) {
			a := t.Assets[platform]
			fmt.Fprintf(&b, "\n[tools.%s.assets.%s]\nname = %s\nsha256 = %s\n",
				tomlString(spec), tomlKey(platform), tomlString(a.Name), tomlString(a.SHA256))
		}
	}
	return []byte(b.String())
}

// tomlString writes s as a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// tomlKey writes a table key bare when TOML allows ("darwin-arm64"), quoted
// otherwise.
func tomlKey(s string) string {
	bare := s != ""
	for _, r := range s {
		if !(r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			bare = false
		}
	}
	if bare {
		return s
	}
	return tomlString(s)
}

// empty reports whether the lock pins nothing.
func (l *lockFile) empty() bool { return len(l.Packages) == 0 && len(l.Tools) == 0 }

// writeLockFile writes the lock file if its content would change, and reports
// whether it did. An empty lock is not written unless the file already exists.
func writeLockFile(path string, l *lockFile) (bool, error) {
	data := l.encode()
	old, err := os.ReadFile(path)
	switch {
	case err == nil:
		// Git may check the file out with CRLF line endings on Windows.
		if bytes.Equal(bytes.ReplaceAll(old, []byte("\r\n"), []byte("\n")), data) {
			return false, nil
		}
	case !errors.Is(err, fs.ErrNotExist):
		return false, err
	case l.empty():
		return false, nil
	}
	return true, replaceFileAtomic(path, data, 0644)
}

// toolPin returns the tag and this platform's asset pinned for a tool spec.
func (l *lockFile) toolPin(spec string) (tag string, asset lockAsset, ok bool) {
	t, found := l.Tools[spec]
	if !found {
		return "", lockAsset{}, false
	}
	asset, ok = t.Assets[lockPlatform()]
	asset.SHA256 = strings.ToLower(asset.SHA256)
	return t.Tag, asset, ok && asset.SHA256 != ""
}

// packagePin returns the hash pinned for a package spec.
func (l *lockFile) packagePin(spec string) (string, bool) {
	p, ok := l.Packages[spec]
	return strings.ToLower(p.SHA256), ok && p.SHA256 != ""
}

// pinTool pins this platform's asset of a tool, keeping the other platforms'.
func (l *lockFile) pinTool(spec string, r installReceipt) {
	if l.Tools == nil {
		l.Tools = map[string]lockTool{}
	}
	t := l.Tools[spec]
	t.Tag = r.Tag
	t.Assets = maps.Clone(t.Assets)
	if t.Assets == nil {
		t.Assets = map[string]lockAsset{}
	}
	t.Assets[lockPlatform()] = lockAsset{Name: r.Asset, SHA256: r.SHA256}
	l.Tools[spec] = t
}

func (l *lockFile) pinPackage(spec string, r installReceipt) {
	if l.Packages == nil {
		l.Packages = map[string]lockPackage{}
	}
	l.Packages[spec] = lockPackage{URL: r.URL, SHA256: r.SHA256}
}

// prune drops the pins of everything chain.toml no longer lists.
func (l *lockFile) prune(config ChainLinkConfig) {
	listed := func(specs map[string]string, spec string) bool {
		for _, s := range specs {
			if s == spec {
				return true
			}
		}
		return false
	}
	maps.DeleteFunc(l.Tools, func(spec string, _ lockTool) bool { return !listed(config.Tools, spec) })
	maps.DeleteFunc(l.Packages, func(spec string, _ lockPackage) bool { return !listed(config.Packages, spec) })
}

// ---------- Receipts ----------

// installReceipt records what a copy in the global cache was installed from.
// It is written after the copy is in place, so a copy without one (installed
// by an older chainlink, or interrupted) is simply one nothing is known about.
type installReceipt struct {
	Spec     string `json:"spec"`
	Platform string `json:"platform,omitempty"` // tools: the lockPlatform it was installed for
	Tag      string `json:"tag,omitempty"`      // tools: the release tag the spec resolved to
	Asset    string `json:"asset,omitempty"`    // tools: the release asset's name
	URL      string `json:"url"`
	SHA256   string `json:"sha256"`
}

// receiptPath is where the receipt of the cached copy in dir is kept:
// ~/.chainlink/receipts/<dir relative to ~/.chainlink>.json. Receipts sit
// outside the copies so nothing that reads a package or tool folder sees them.
func receiptPath(home, dir string) string {
	root := filepath.Join(home, ".chainlink")
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return filepath.Join(root, "receipts", rel+".json")
}

// readReceipt returns the receipt of the cached copy in dir. A tool installed
// for another platform (a home folder shared between machines) has no receipt
// as far as this one is concerned.
func readReceipt(home, dir string) (installReceipt, bool) {
	var r installReceipt
	path := receiptPath(home, dir)
	if path == "" || !dirExists(dir) {
		return r, false
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &r) != nil || len(r.SHA256) != sha256.Size*2 {
		return installReceipt{}, false
	}
	if r.Platform != "" && r.Platform != lockPlatform() {
		return installReceipt{}, false
	}
	r.SHA256 = strings.ToLower(r.SHA256)
	return r, true
}

func writeReceipt(home, dir string, r installReceipt) error {
	path := receiptPath(home, dir)
	if path == "" {
		return fmt.Errorf("no receipt path for %s", dir)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return replaceFileAtomic(path, append(data, '\n'), 0644)
}

// ---------- Checking downloads ----------

// verifyError is a download that is not the file it should be: a hash that
// differs from a pin, or a pinned asset the release no longer has. Nothing is
// installed from such a download. It is made by verifyFailed, so it always
// carries a code.
type verifyError struct{ msg string }

func (e *verifyError) Error() string { return e.msg }

// verifyFailed makes a verifyError with its code: codeVerificationFailed for a
// download that failed a check, codeCacheDiffersFromLock for a cached copy
// that is not the file chain.lock pins. errors.As still finds the verifyError.
func verifyFailed(code errorCode, format string, a ...any) error {
	return withCode(code, &verifyError{fmt.Sprintf(format, a...)})
}

// hashMismatch names both hashes: the one expected, with who expects it
// ("chain.lock pins"), and the one the download has.
func hashMismatch(what, expects, want, got, advice string) error {
	msg := fmt.Sprintf("SHA-256 mismatch for %s: %s %s, but the download is %s; nothing was installed", what, expects, want, got)
	if advice != "" {
		msg += " (" + advice + ")"
	}
	return verifyFailed(codeVerificationFailed, "%s", msg)
}

const repinAdvice = "if the file was replaced upstream on purpose, 'chainlink install --repin' pins it again"

// fileSHA256 returns the SHA-256 of a file as lowercase hex.
func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// githubSHA256 returns the hash in a GitHub release asset's digest
// ("sha256:<hex>"). Assets uploaded before GitHub computed digests have none.
func githubSHA256(digest string) (string, bool) {
	hash, ok := strings.CutPrefix(strings.ToLower(strings.TrimSpace(digest)), "sha256:")
	return hash, ok && len(hash) == sha256.Size*2
}

// downloadPin says what a download must be. The zero value checks a download
// against chain.lock in the current folder.
type downloadPin struct {
	// Refetch downloads even when a copy is cached, and replaces that copy.
	Refetch bool
	// Repin ignores chain.lock: whatever is downloaded now is what gets pinned.
	Repin bool

	// What chain.lock pins, filled in by load: the hash, and for tools the
	// release tag and the asset's name.
	sha256, tag, asset string
	// got is the hash of the downloaded file, set by verify.
	got string
}

// load reads this project's pin for spec from chain.lock in the current
// folder. No lock file, or no entry for spec, pins nothing.
func (p *downloadPin) load(kind, spec string) error {
	if p.Repin {
		return nil
	}
	lock, err := readLockFile(lockFileName)
	if err != nil {
		return err
	}
	if kind == "package" {
		p.sha256, _ = lock.packagePin(spec)
		return nil
	}
	if tag, asset, ok := lock.toolPin(spec); ok {
		p.sha256, p.tag, p.asset = asset.SHA256, tag, asset.Name
	}
	return nil
}

// releaseTag is the tag to look the release up by: the one chain.lock
// resolved, else the one in the spec.
func (p *downloadPin) releaseTag(specTag string) string {
	if p.tag != "" {
		return p.tag
	}
	return specTag
}

// selectAsset picks the release asset to download: the one chain.lock names
// for this platform, else what selectAsset picks.
func (p *downloadPin) selectAsset(assets []GitHubAsset) (*GitHubAsset, error) {
	if p.asset == "" {
		return selectAsset(assets, runtime.GOOS, runtime.GOARCH)
	}
	for i := range assets {
		if assets[i].Name == p.asset {
			return &assets[i], nil
		}
	}
	return nil, verifyFailed(codeVerificationFailed, "%s pins the asset %s for %s, but the release has no asset of that name (%s)",
		lockFileName, p.asset, lockPlatform(), repinAdvice)
}

// verify checks the downloaded file against everything that says what it
// should be: the chain.lock pin, the digests this chainlink was built with
// (the bundled Lune) and the digest GitHub's release API reports.
func (p *downloadPin) verify(path, spec string, asset *GitHubAsset) error {
	got, err := fileSHA256(path)
	if err != nil {
		return fmt.Errorf("failed to hash the download: %w", err)
	}
	what := spec
	if asset != nil {
		what += " (" + asset.Name + ")"
	}
	if p.sha256 != "" && p.sha256 != got {
		return hashMismatch(what, lockFileName+" pins", p.sha256, got, repinAdvice)
	}
	if asset != nil {
		if built := bundledLuneAssets(spec); built != nil {
			want, listed := built[asset.Name]
			if !listed {
				// An asset added to the release later must not get around the check.
				return verifyFailed(codeVerificationFailed, "%s is not one of the release assets this chainlink was built to expect for %s; nothing was installed", asset.Name, spec)
			}
			if want != got {
				return hashMismatch(what, "this chainlink was built expecting", want, got, "")
			}
		}
		if want, ok := githubSHA256(asset.Digest); ok && want != got {
			return hashMismatch(what, "GitHub's release API reports", want, got, "")
		}
	}
	p.got = got
	return nil
}

// installed records what the copy just installed into dir was built from. A
// receipt that can't be written only costs a later re-download, so it is a
// warning.
func (p *downloadPin) installed(home, dir string, r installReceipt) {
	r.SHA256 = p.got
	if err := writeReceipt(home, dir, r); err != nil {
		warnf("failed to record what %s was installed from: %v", r.Spec, err)
	}
}

// placeInstall moves a fully prepared copy to dest. With replace, a copy
// already there is moved into the staging dir first (which the caller
// removes) and put back if the new one can't be moved in.
func placeInstall(src, dest, staging string, replace bool) error {
	if !replace || !dirExists(dest) {
		return moveIntoPlace(src, dest)
	}
	old := filepath.Join(staging, "replaced")
	if err := os.Rename(dest, old); err != nil {
		return fmt.Errorf("failed to replace %s (is it in use?): %w", dest, err)
	}
	if err := os.Rename(src, dest); err != nil {
		if restoreErr := os.Rename(old, dest); restoreErr != nil {
			return fmt.Errorf("failed to replace %s: %w (also failed to put the old copy back: %v)", dest, err, restoreErr)
		}
		return fmt.Errorf("failed to replace %s: %w", dest, err)
	}
	return nil
}

// ---------- chainlink install ----------

// installItem is one tool or package of chain.toml in `chainlink install
// --json`.
type installItem struct {
	Kind string `json:"kind"` // "package" or "tool"
	Name string `json:"name"` // its key in chain.toml
	Spec string `json:"spec"`
	// Cached: a copy is in the global cache.
	Cached bool `json:"cached"`
	// Pinned: chain.lock pins its SHA-256 (for a tool, this platform's asset).
	Pinned bool   `json:"pinned"`
	SHA256 string `json:"sha256,omitempty"` // the pinned hash
	// Verified: the cached copy is known to be built from the pinned file.
	Verified bool `json:"verified"`

	dir     string // the cached copy, or where it will go
	receipt installReceipt
	known   bool // receipt is set
}

// needsFetch reports whether install has to download a cached item again to
// know what it is: nothing recorded what it was installed from, or it was
// installed from a different file than chain.lock pins.
func (it installItem) needsFetch() bool {
	return it.Cached && (!it.known || (it.Pinned && it.receipt.SHA256 != it.SHA256))
}

// lockItems describes every item of config against the lock and the global
// cache, in install order: packages then tools, each sorted by name. The
// specs must be valid (planDownloads has checked them).
func lockItems(config ChainLinkConfig, home string, lock *lockFile) []installItem {
	items := []installItem{}
	add := func(it installItem) {
		it.receipt, it.known = readReceipt(home, it.dir)
		it.Verified = it.Pinned && it.known && it.receipt.SHA256 == it.SHA256
		items = append(items, it)
	}
	for _, alias := range slices.Sorted(maps.Keys(config.Packages)) {
		spec := config.Packages[alias]
		scope, name, version, err := parsePackageSpec(spec)
		if err != nil {
			continue
		}
		it := installItem{Kind: "package", Name: alias, Spec: spec, dir: packageInstallDir(home, scope, name, version)}
		it.Cached = dirExists(it.dir)
		it.SHA256, it.Pinned = lock.packagePin(spec)
		add(it)
	}
	for _, alias := range slices.Sorted(maps.Keys(config.Tools)) {
		spec := config.Tools[alias]
		s, err := parseToolSpec(spec)
		if err != nil {
			continue
		}
		it := installItem{Kind: "tool", Name: alias, Spec: spec}
		it.dir, it.Cached = installedToolDir(home, s, alias)
		if _, asset, ok := lock.toolPin(spec); ok {
			it.SHA256, it.Pinned = asset.SHA256, true
		}
		add(it)
	}
	return items
}

// fetchItem downloads one item again, replacing its cached copy.
func fetchItem(it installItem, repin bool) error {
	pin := &downloadPin{Refetch: true, Repin: repin}
	if it.Kind == "package" {
		return installPackage(it.Name, it.Spec, pin)
	}
	_, err := installToolDir(it.Name, it.Spec, pin)
	return err
}

// verifyCachedItems is the first half of rule 2 above: it downloads again
// every cached item whose origin is unknown or differs from its pin, checking
// the download against the pin. With repin it downloads everything again and
// checks nothing against chain.lock.
//
// A copy cached by an older chainlink was working before this one looked at
// it, so failing to reach the network for it is a warning and it stays
// unverified. A download that is not the pinned file is always an error.
func verifyCachedItems(items []installItem, repin bool) error {
	fetched := map[string]bool{} // two names in chain.toml may share a spec
	for _, it := range items {
		if fetched[it.Kind+" "+it.Spec] {
			continue
		}
		switch {
		case repin && it.Cached:
			status("Pinning", sgrCyan, "%s %s", it.Spec, dim("(downloading it again)"))
		case repin:
			status("Pinning", sgrCyan, "%s", it.Spec)
		case !it.needsFetch():
			continue
		case !it.known:
			status("Verifying", sgrCyan, "%s %s", it.Spec, dim("(cached before its hash was recorded; downloading it again)"))
		default:
			status("Verifying", sgrCyan, "%s %s", it.Spec, dim("(the cached copy is not the file "+lockFileName+" pins; downloading it again)"))
		}
		fetched[it.Kind+" "+it.Spec] = true
		err := fetchItem(it, repin)
		var bad *verifyError
		switch {
		case err == nil:
		case repin || it.known || errors.As(err, &bad):
			return fmt.Errorf("%s %s: %w", it.Kind, it.Spec, err)
		default:
			warnf("could not verify %s %s, still using the cached copy: %v", it.Kind, it.Spec, err)
		}
	}
	return nil
}

// pinItems is the second half of rule 2: it pins from the cache's receipts
// what lock does not pin yet (with repin: everything), and drops the pins of
// what chain.toml no longer lists. It returns how many pins it set.
func pinItems(config ChainLinkConfig, home string, lock *lockFile, repin bool) (int, error) {
	pinned := 0
	for _, it := range lockItems(config, home, lock) {
		switch {
		case !it.known:
			continue
		case it.Pinned && it.receipt.SHA256 == it.SHA256:
			continue
		case it.Pinned && !repin:
			return pinned, verifyFailed(codeCacheDiffersFromLock, "the cached %s %s was installed from a file with SHA-256 %s, but %s pins %s (%s)",
				it.Kind, it.Spec, it.receipt.SHA256, lockFileName, it.SHA256, repinAdvice)
		}
		if it.Kind == "package" {
			lock.pinPackage(it.Spec, it.receipt)
		} else {
			lock.pinTool(it.Spec, it.receipt)
		}
		pinned++
	}
	lock.prune(config)
	return pinned, nil
}

// lockAfterInstall writes chain.lock once everything is installed, and
// returns the items as they are now.
func lockAfterInstall(config ChainLinkConfig, home string, repin bool) ([]installItem, error) {
	lock, err := readLockFile(lockFileName)
	if err != nil {
		return nil, err
	}
	pinned, err := pinItems(config, home, lock, repin)
	if err != nil {
		return nil, err
	}
	changed, err := writeLockFile(lockFileName, lock)
	if err != nil {
		return nil, fmt.Errorf("failed to write %s: %w", lockFileName, err)
	}
	switch {
	case pinned > 0:
		status("Pinned", sgrGreen, "%d item(s) in %s", pinned, lockFileName)
	case changed:
		status("Updated", sgrGreen, "%s", lockFileName)
	}
	return lockItems(config, home, lock), nil
}

// countPinned is how many items chain.lock pins.
func countPinned(items []installItem) int {
	n := 0
	for _, it := range items {
		if it.Pinned {
			n++
		}
	}
	return n
}

// reportLockPlan prints, for a dry run, what install would do about the lock
// beyond the first-time downloads: the cached copies it would download again.
func reportLockPlan(items []installItem, repin bool) {
	for _, it := range items {
		switch {
		case !it.Cached:
			// Listed as a download already.
		case repin:
			status("Would pin", sgrCyan, "%s %s %s", it.Kind, it.Spec, dim("(downloading it again)"))
		case !it.known:
			status("Would verify", sgrCyan, "%s %s %s", it.Kind, it.Spec, dim("(cached before its hash was recorded; downloads it again)"))
		case it.needsFetch():
			status("Would verify", sgrCyan, "%s %s %s", it.Kind, it.Spec, dim("(the cached copy is not the file "+lockFileName+" pins; downloads it again)"))
		case !it.Pinned:
			status("Would pin", sgrCyan, "%s %s %s", it.Kind, it.Spec, dim("sha256:"+it.receipt.SHA256))
		}
	}
}

// syncLockFile brings chain.lock in line with chain.toml after add or remove
// edited it: stale pins go, and what is already cached with a known origin is
// pinned. Nothing is downloaded, so anything else is pinned by the next
// install. chain.toml is already saved, so a failure here is a warning.
func syncLockFile() {
	err := func() error {
		var config ChainLinkConfig
		if _, err := toml.DecodeFile("chain.toml", &config); err != nil {
			return err
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		lock, err := readLockFile(lockFileName)
		if err != nil {
			return err
		}
		if _, err := pinItems(config, home, lock, false); err != nil {
			return err
		}
		changed, err := writeLockFile(lockFileName, lock)
		if changed && err == nil {
			status("Updated", sgrGreen, "%s", lockFileName)
		}
		return err
	}()
	if err != nil {
		warnf("%s was not updated: %v (run 'chainlink install')", lockFileName, err)
	}
}

// checkCachedTool refuses to run a cached tool that is known to have been
// installed from a different file than this project's chain.lock pins. A
// copy with no receipt can't be told apart here; `chainlink install` deals
// with those.
func checkCachedTool(home, dir, spec string) error {
	receipt, known := readReceipt(home, dir)
	if !known {
		return nil
	}
	lock, err := readLockFile(lockFileName)
	if err != nil {
		return err
	}
	if _, asset, ok := lock.toolPin(spec); ok && asset.SHA256 != receipt.SHA256 {
		return verifyFailed(codeCacheDiffersFromLock, "the cached %s was installed from a file with SHA-256 %s, but %s pins %s; run 'chainlink install' to download and check the pinned file",
			spec, receipt.SHA256, lockFileName, asset.SHA256)
	}
	return nil
}

// ---------- Release checksums ----------

// sumsAssetName is the checksum file ChainLink's releases publish next to the
// binaries, in the format of `sha256sum`.
const sumsAssetName = "SHA256SUMS"

// maxSumsBytes caps how much of a checksum file is read.
const maxSumsBytes = 1 << 20

// parseSHA256Sums reads `sha256sum` output: "<hex>  <name>" per line, with an
// optional '*' before the name (binary mode).
func parseSHA256Sums(data []byte) map[string]string {
	sums := map[string]string{}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) != 2 || len(fields[0]) != sha256.Size*2 {
			continue
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			continue
		}
		sums[strings.TrimPrefix(fields[1], "*")] = strings.ToLower(fields[0])
	}
	return sums
}

// verifyReleaseBinary checks a downloaded ChainLink release binary against
// the release's SHA256SUMS file and the digest GitHub reports for the asset.
// It returns the binary's hash and what vouched for it. A mismatch, or a sums
// file that can't be read or doesn't list the binary, is an error. A release
// that has no sums file (every one before they were published) only warns.
func verifyReleaseBinary(rel *GitHubRelease, asset *GitHubAsset, path, staging string) (sum string, by []string, err error) {
	sum, err = fileSHA256(path)
	if err != nil {
		return "", nil, fmt.Errorf("failed to hash the download: %w", err)
	}
	what := "chainlink " + rel.TagName + " (" + asset.Name + ")"

	var sums *GitHubAsset
	for i := range rel.Assets {
		if rel.Assets[i].Name == sumsAssetName {
			sums = &rel.Assets[i]
			break
		}
	}
	if sums != nil {
		listed, err := downloadSHA256Sums(sums.BrowserDownloadURL, filepath.Join(staging, sumsAssetName))
		if err != nil {
			return "", nil, fmt.Errorf("failed to read the release's %s, so the download can't be checked: %w", sumsAssetName, err)
		}
		want, ok := listed[asset.Name]
		if !ok {
			return "", nil, verifyFailed(codeVerificationFailed, "the %s of release %s does not list %s; nothing was installed", sumsAssetName, rel.TagName, asset.Name)
		}
		if want != sum {
			return "", nil, hashMismatch(what, "the release's "+sumsAssetName+" lists", want, sum, "")
		}
		by = append(by, sumsAssetName)
	}
	if want, ok := githubSHA256(asset.Digest); ok {
		if want != sum {
			return "", nil, hashMismatch(what, "GitHub's release API reports", want, sum, "")
		}
		by = append(by, "github-digest")
	}

	switch {
	case sums != nil:
	case len(by) > 0:
		warnf("release %s has no %s file; the download was checked only against the digest GitHub reports", rel.TagName, sumsAssetName)
	default:
		warnf("release %s has no %s file and GitHub reports no digest for %s; the download was not verified", rel.TagName, sumsAssetName, asset.Name)
	}
	return sum, by, nil
}

// downloadSHA256Sums downloads a checksum file to dest and parses it.
func downloadSHA256Sums(url, dest string) (map[string]string, error) {
	if err := downloadFile(url, dest); err != nil {
		return nil, err
	}
	f, err := os.Open(dest)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSumsBytes))
	if err != nil {
		return nil, err
	}
	return parseSHA256Sums(data), nil
}
