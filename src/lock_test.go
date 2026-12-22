package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func lockSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

const lockTestToml = "[Packages]\nKnit = \"sleitnick/knit@1.7.0\"\n\n[Tools]\nselene = \"Kampfkarren/selene@0.32.0\"\n"

// lockTestProject is a project folder with one package and one tool in
// chain.toml, a fake registry and a fake GitHub serving them, and an empty
// home. asset is the tool's release asset for this machine.
type lockTestProject struct {
	home  string
	g     *installFakeGitHub
	w     *installFakePackageRegistry
	asset string
}

func newLockTestProject(t *testing.T) *lockTestProject {
	t.Helper()
	p := &lockTestProject{}
	p.home, _ = installTestHome(t)
	t.Chdir(t.TempDir())
	p.g = installNewFakeGitHub(t, "Kampfkarren/selene")
	p.asset = installSetupRelease(t, p.g, "0.32.0", "selene")
	p.w = installNewFakePackageRegistry(t)
	p.w.pkgs["sleitnick/knit/1.7.0"] = installMakeZip(t, []installEntry{{Name: "src/init.luau", Body: "return {}"}})
	cliWriteFile(t, "chain.toml", lockTestToml, 0644)
	return p
}

func (p *lockTestProject) toolDir() string {
	return filepath.Join(p.home, ".chainlink", "tools", "selene", "0.32.0")
}

func (p *lockTestProject) packageDir() string {
	return packageInstallDir(p.home, "sleitnick", "knit", "1.7.0")
}

// clearCache removes every cached copy and receipt, as on another machine.
func (p *lockTestProject) clearCache(t *testing.T) {
	t.Helper()
	for _, d := range []string{"tools", "packages", "receipts"} {
		if err := os.RemoveAll(filepath.Join(p.home, ".chainlink", d)); err != nil {
			t.Fatal(err)
		}
	}
}

// install runs `chainlink install --json` with args and returns the exit
// code, the result (on success) and the error message (on failure).
func (p *lockTestProject) install(t *testing.T, args ...string) (int, installResult, string) {
	t.Helper()
	code, out, errOut := runCLI(t, append([]string{"install", "--json"}, args...)...)
	var res installResult
	var e jsonError
	if code == exitOK {
		oneJSONLine(t, out, &res)
	} else {
		oneJSONLine(t, errOut, &e)
	}
	return code, res, e.Error
}

func lockMustRead(t *testing.T) *lockFile {
	t.Helper()
	l, err := readLockFile(lockFileName)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func lockItem(t *testing.T, res installResult, kind string) installItem {
	t.Helper()
	for _, it := range res.Items {
		if it.Kind == kind {
			return it
		}
	}
	t.Fatalf("no %s in items %+v", kind, res.Items)
	return installItem{}
}

// captureStderr returns what fn writes to stderr: warnings, and in JSON mode
// the status lines too.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// Read while fn runs: a pipe holds little, and a full one blocks the writer.
	read := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		read <- string(data)
	}()
	old := os.Stderr
	os.Stderr = w
	func() {
		defer func() {
			os.Stderr = old
			setJSONMode(false) // JSON mode sent status lines to the pipe
			w.Close()
		}()
		fn()
	}()
	return <-read
}

func TestLockFileRoundTrip(t *testing.T) {
	t.Chdir(t.TempDir())
	l := &lockFile{}
	l.pinPackage("sleitnick/knit@1.7.0", installReceipt{URL: "https://example.com/knit", SHA256: strings.Repeat("a", 64)})
	l.Tools = map[string]lockTool{
		"Kampfkarren/selene@0.32.0": {Tag: "v0.32.0", Assets: map[string]lockAsset{
			"windows-amd64": {Name: "selene-0.32.0-windows.exe", SHA256: strings.Repeat("c", 64)},
			"darwin-arm64":  {Name: "selene-0.32.0-macos.zip", SHA256: strings.Repeat("b", 64)},
		}},
		"JohnnyMorganz/StyLua@2.0.0": {Tag: "v2.0.0", Assets: map[string]lockAsset{
			"linux-amd64": {Name: "stylua-linux-x86_64.zip", SHA256: strings.Repeat("d", 64)},
		}},
	}
	first := l.encode()
	text := string(first)
	if !strings.HasPrefix(text, "# Written by") || !strings.Contains(text, "version = 1") {
		t.Errorf("lock file has no header or version:\n%s", text)
	}
	// Sorted, so a change is a small diff: StyLua before selene, darwin before windows.
	order := []string{`"JohnnyMorganz/StyLua@2.0.0"`, `"Kampfkarren/selene@0.32.0"]`, "darwin-arm64", "windows-amd64"}
	at := 0
	for _, want := range order {
		i := strings.Index(text[at:], want)
		if i < 0 {
			t.Fatalf("%s missing or out of order in:\n%s", want, text)
		}
		at += i
	}
	for range 5 {
		if again := l.encode(); !bytes.Equal(first, again) {
			t.Fatal("encoding the same lock twice gave different bytes")
		}
	}

	if changed, err := writeLockFile(lockFileName, l); err != nil || !changed {
		t.Fatalf("first write: changed %v, err %v", changed, err)
	}
	back := lockMustRead(t)
	tag, asset, ok := back.toolPin("Kampfkarren/selene@0.32.0")
	wantAsset, wantOK := l.Tools["Kampfkarren/selene@0.32.0"].Assets[lockPlatform()]
	if ok != wantOK || (ok && (tag != "v0.32.0" || asset != wantAsset)) {
		t.Errorf("toolPin = %q, %+v, %v", tag, asset, ok)
	}
	if got := back.Tools["Kampfkarren/selene@0.32.0"].Assets["windows-amd64"].Name; got != "selene-0.32.0-windows.exe" {
		t.Errorf("windows asset name = %q", got)
	}
	if hash, ok := back.packagePin("sleitnick/knit@1.7.0"); !ok || hash != strings.Repeat("a", 64) {
		t.Errorf("packagePin = %q, %v", hash, ok)
	}

	// The same pins are not written again, even if git checked the file out
	// with CRLF line endings.
	crlf := bytes.ReplaceAll(first, []byte("\n"), []byte("\r\n"))
	os.WriteFile(lockFileName, crlf, 0644)
	if changed, err := writeLockFile(lockFileName, back); err != nil || changed {
		t.Errorf("unchanged lock: changed %v, err %v", changed, err)
	}

	// Keys and values that need escaping survive the round trip.
	odd := &lockFile{}
	odd.pinPackage("sc\"ope/na me@1.0.0", installReceipt{URL: "https://example.com/a\tb", SHA256: strings.Repeat("a", 64)})
	odd.Tools = map[string]lockTool{"o/t@1": {Tag: "1", Assets: map[string]lockAsset{"odd platform": {Name: `a\b.exe`, SHA256: strings.Repeat("b", 64)}}}}
	os.WriteFile(lockFileName, odd.encode(), 0644)
	if got := lockMustRead(t); got.Packages["sc\"ope/na me@1.0.0"].URL != "https://example.com/a\tb" || got.Tools["o/t@1"].Assets["odd platform"].Name != `a\b.exe` {
		t.Errorf("escaped lock read back as %+v from:\n%s", got, odd.encode())
	}

	// Nothing to pin and no file: none is created.
	os.Remove(lockFileName)
	if changed, _ := writeLockFile(lockFileName, &lockFile{}); changed || fileExists(lockFileName) {
		t.Error("an empty lock file was created")
	}

	os.WriteFile(lockFileName, []byte("version = 99\n"), 0644)
	if _, err := readLockFile(lockFileName); err == nil || !strings.Contains(err.Error(), "chainlink update") {
		t.Errorf("newer format: err = %v", err)
	}
	os.WriteFile(lockFileName, []byte("<<<<<<< HEAD\n"), 0644)
	if _, err := readLockFile(lockFileName); err == nil {
		t.Error("a lock file with conflict markers was read")
	}
}

func TestInstallWritesLockAndVerifiesAgainstIt(t *testing.T) {
	p := newLockTestProject(t)

	// Nothing is pinned before the first install.
	code, plan, _ := p.install(t, "--dry-run")
	if code != exitOK || len(plan.Items) != 2 || plan.Pinned != 0 || plan.Items[0].Pinned || plan.Items[0].Cached {
		t.Fatalf("dry run before install: code %d, %+v", code, plan)
	}
	if fileExists(lockFileName) {
		t.Fatal("--dry-run wrote chain.lock")
	}

	// The first install trusts what it downloads and pins it.
	code, res, msg := p.install(t, "--yes")
	if code != exitOK {
		t.Fatalf("install: %s", msg)
	}
	wantTool, wantPkg := lockSHA(p.g.files[p.asset]), lockSHA(p.w.pkgs["sleitnick/knit/1.7.0"])
	if res.Pinned != 2 || len(res.Downloads) != 2 {
		t.Errorf("result = %+v", res)
	}
	for kind, want := range map[string]string{"tool": wantTool, "package": wantPkg} {
		if it := lockItem(t, res, kind); !it.Cached || !it.Pinned || !it.Verified || it.SHA256 != want {
			t.Errorf("%s item = %+v, want pinned to %s", kind, it, want)
		}
	}
	lock := lockMustRead(t)
	tag, asset, ok := lock.toolPin("Kampfkarren/selene@0.32.0")
	if !ok || tag != "0.32.0" || asset.Name != p.asset || asset.SHA256 != wantTool {
		t.Errorf("tool pin = %q, %+v, %v", tag, asset, ok)
	}
	if hash, ok := lock.packagePin("sleitnick/knit@1.7.0"); !ok || hash != wantPkg {
		t.Errorf("package pin = %q, %v", hash, ok)
	}
	if url := lock.Packages["sleitnick/knit@1.7.0"].URL; !strings.HasSuffix(url, "/sleitnick/knit/1.7.0") {
		t.Errorf("package url = %q", url)
	}
	before, _ := os.ReadFile(lockFileName)

	// Installing again downloads nothing and leaves the file alone.
	requests := p.g.requests.Load() + p.w.requests.Load()
	if code, res, msg = p.install(t); code != exitOK || res.Pinned != 2 || len(res.Downloads) != 0 {
		t.Fatalf("second install: code %d, %+v, %s", code, res, msg)
	}
	if n := p.g.requests.Load() + p.w.requests.Load() - requests; n != 0 {
		t.Errorf("second install made %d requests", n)
	}
	if after, _ := os.ReadFile(lockFileName); !bytes.Equal(before, after) {
		t.Errorf("second install changed chain.lock:\n%s", after)
	}

	// On another machine the downloads match the lock.
	p.clearCache(t)
	code, plan, _ = p.install(t, "--dry-run")
	if it := lockItem(t, plan, "tool"); code != exitOK || !it.Pinned || it.Cached || it.Verified || plan.Pinned != 2 {
		t.Errorf("dry run with a lock and no cache: %+v", plan)
	}
	if code, res, msg = p.install(t, "--yes"); code != exitOK || !lockItem(t, res, "tool").Verified || !lockItem(t, res, "package").Verified {
		t.Fatalf("install against the lock: code %d, %+v, %s", code, res, msg)
	}
	if after, _ := os.ReadFile(lockFileName); !bytes.Equal(before, after) {
		t.Errorf("a matching install changed chain.lock:\n%s", after)
	}
}

func TestInstallRefusesDownloadThatDiffersFromLock(t *testing.T) {
	for _, kind := range []string{"tool", "package"} {
		t.Run(kind, func(t *testing.T) {
			p := newLockTestProject(t)
			if code, _, msg := p.install(t, "--yes"); code != exitOK {
				t.Fatalf("install: %s", msg)
			}
			before, _ := os.ReadFile(lockFileName)

			// Upstream now serves something else for the same version.
			var want, got string
			if kind == "tool" {
				want = lockSHA(p.g.files[p.asset])
				p.g.files[p.asset] = installMakeTar(t, []installEntry{{Name: installBinName("selene"), Body: "evil", Mode: 0755}}, "gz")
				got = lockSHA(p.g.files[p.asset])
			} else {
				want = lockSHA(p.w.pkgs["sleitnick/knit/1.7.0"])
				p.w.pkgs["sleitnick/knit/1.7.0"] = installMakeZip(t, []installEntry{{Name: "src/init.luau", Body: "return 'evil'"}})
				got = lockSHA(p.w.pkgs["sleitnick/knit/1.7.0"])
			}
			p.clearCache(t)

			code, _, msg := p.install(t, "--yes")
			if code != exitFailure {
				t.Fatalf("exit code = %d, want %d (%s)", code, exitFailure, msg)
			}
			for _, part := range []string{want, got, lockFileName, "mismatch", "--repin"} {
				if !strings.Contains(msg, part) {
					t.Errorf("error does not mention %q: %s", part, msg)
				}
			}
			dir := p.toolDir()
			if kind == "package" {
				dir = p.packageDir()
			}
			if dirExists(dir) {
				t.Errorf("the mismatching %s was installed", kind)
			}
			if after, _ := os.ReadFile(lockFileName); !bytes.Equal(before, after) {
				t.Error("a failed install changed chain.lock")
			}

			// --repin is the deliberate way to accept the new file.
			code, res, msg := p.install(t, "--yes", "--repin")
			if code != exitOK {
				t.Fatalf("install --repin: %s", msg)
			}
			if it := lockItem(t, res, kind); it.SHA256 != got || !it.Verified {
				t.Errorf("after --repin: %+v, want pinned to %s", it, got)
			}
			if !dirExists(dir) {
				t.Errorf("--repin did not install the %s", kind)
			}
		})
	}
}

// A lock that pins only another platform's asset has no entry for this one:
// this platform is trusted on first use, and the other's pin is kept.
func TestInstallPinsThisPlatformBesideOthers(t *testing.T) {
	p := newLockTestProject(t)
	other := lockAsset{Name: "selene-plan9-mips.tar.gz", SHA256: strings.Repeat("e", 64)}
	l := &lockFile{Tools: map[string]lockTool{
		"Kampfkarren/selene@0.32.0": {Tag: "0.32.0", Assets: map[string]lockAsset{"plan9-mips": other}},
		"Gone/tool@1.0.0":           {Tag: "1.0.0", Assets: map[string]lockAsset{"plan9-mips": other}},
	}}
	if _, err := writeLockFile(lockFileName, l); err != nil {
		t.Fatal(err)
	}

	code, plan, _ := p.install(t, "--dry-run")
	if it := lockItem(t, plan, "tool"); code != exitOK || it.Pinned {
		t.Errorf("a pin for another platform counted as pinned: %+v", it)
	}
	if code, _, msg := p.install(t, "--yes"); code != exitOK {
		t.Fatalf("install: %s", msg)
	}
	lock := lockMustRead(t)
	assets := lock.Tools["Kampfkarren/selene@0.32.0"].Assets
	if assets["plan9-mips"] != other || assets[lockPlatform()].SHA256 != lockSHA(p.g.files[p.asset]) {
		t.Errorf("assets = %+v", assets)
	}
	if _, ok := lock.Tools["Gone/tool@1.0.0"]; ok {
		t.Error("the pin of a tool that is not in chain.toml was kept")
	}
}

// Copies cached by a chainlink that recorded no hash are downloaded again,
// once, so they can be checked and pinned.
func TestInstallVerifiesCopiesCachedBeforeTheLock(t *testing.T) {
	legacy := func(t *testing.T, p *lockTestProject) {
		t.Helper()
		installWriteFile(t, filepath.Join(p.toolDir(), "old-marker"), []byte("old"), 0644)
		installWriteFile(t, filepath.Join(p.toolDir(), installBinName("selene")), installELF, 0755)
		installWriteFile(t, filepath.Join(p.packageDir(), "old-marker"), []byte("old"), 0644)
	}

	t.Run("downloads again and pins", func(t *testing.T) {
		p := newLockTestProject(t)
		legacy(t, p)
		code, plan, _ := p.install(t, "--dry-run")
		if it := lockItem(t, plan, "tool"); code != exitOK || !it.Cached || it.Pinned || it.Verified || len(plan.Downloads) != 0 {
			t.Errorf("dry run: %+v", plan)
		}

		// Nothing is downloaded for the first time, so there is nothing to confirm.
		code, res, msg := p.install(t)
		if code != exitOK {
			t.Fatalf("install: %s", msg)
		}
		if res.Pinned != 2 || !lockItem(t, res, "tool").Verified || !lockItem(t, res, "package").Verified {
			t.Errorf("result = %+v", res)
		}
		for _, dir := range []string{p.toolDir(), p.packageDir()} {
			if installExists(filepath.Join(dir, "old-marker")) {
				t.Errorf("%s was not replaced by the verified download", dir)
			}
		}
		if _, err := findToolBinary(p.toolDir(), "selene", runtime.GOOS); err != nil {
			t.Errorf("tool missing after it was replaced: %v", err)
		}
		if entries, _ := os.ReadDir(filepath.Join(p.home, ".chainlink", ".staging")); len(entries) != 0 {
			t.Errorf("staging not cleaned: %v", entries)
		}

		downloads := p.g.downloads.Load()
		if code, _, _ := p.install(t); code != exitOK || p.g.downloads.Load() != downloads {
			t.Error("the copy was downloaded again although its hash is now recorded")
		}
	})

	t.Run("offline keeps the cached copy unpinned", func(t *testing.T) {
		p := newLockTestProject(t)
		legacy(t, p)
		p.g.failDL.Store(true)
		p.w.fail.Store(true)
		var code int
		var res installResult
		warnings := captureStderr(t, func() { code, res, _ = p.install(t) })
		if code != exitOK || res.Pinned != 0 || lockItem(t, res, "tool").Verified {
			t.Errorf("code %d, result %+v", code, res)
		}
		if !strings.Contains(warnings, "could not verify tool Kampfkarren/selene@0.32.0") || !strings.Contains(warnings, "could not verify package") {
			t.Errorf("warnings = %q", warnings)
		}
		if !installExists(filepath.Join(p.toolDir(), "old-marker")) || fileExists(lockFileName) {
			t.Error("the cached copy was replaced, or a lock written, without a download")
		}
	})

	t.Run("a download that is not the pinned file fails", func(t *testing.T) {
		p := newLockTestProject(t)
		legacy(t, p)
		pinned := strings.Repeat("1", 64)
		l := &lockFile{Packages: map[string]lockPackage{"sleitnick/knit@1.7.0": {URL: "x", SHA256: pinned}}}
		writeLockFile(lockFileName, l)
		code, _, msg := p.install(t)
		if code != exitFailure || !strings.Contains(msg, pinned) || !strings.Contains(msg, lockSHA(p.w.pkgs["sleitnick/knit/1.7.0"])) {
			t.Errorf("code %d, error %q", code, msg)
		}
		if !installExists(filepath.Join(p.packageDir(), "old-marker")) {
			t.Error("the cached copy was replaced by a download that failed the check")
		}
	})
}

// A cached copy known to come from a different file than the lock pins is
// downloaded again and checked against the lock, which is the authority.
func TestInstallRefetchesCopyThatDiffersFromLock(t *testing.T) {
	p := newLockTestProject(t)
	if code, _, msg := p.install(t, "--yes"); code != exitOK {
		t.Fatalf("install: %s", msg)
	}
	before, _ := os.ReadFile(lockFileName)

	// The cache says the tool came from some other file.
	receipt, ok := readReceipt(p.home, p.toolDir())
	if !ok || receipt.Asset != p.asset || receipt.Platform != lockPlatform() || receipt.Tag != "0.32.0" {
		t.Fatalf("receipt = %+v, %v", receipt, ok)
	}
	receipt.SHA256 = strings.Repeat("9", 64)
	if err := writeReceipt(p.home, p.toolDir(), receipt); err != nil {
		t.Fatal(err)
	}
	if err := checkCachedTool(p.home, p.toolDir(), "Kampfkarren/selene@0.32.0"); err == nil || !strings.Contains(err.Error(), "chainlink install") {
		t.Errorf("checkCachedTool = %v, want an error naming 'chainlink install'", err)
	}

	downloads := p.g.downloads.Load()
	code, res, msg := p.install(t)
	if code != exitOK || !lockItem(t, res, "tool").Verified || p.g.downloads.Load() != downloads+1 {
		t.Fatalf("code %d, %+v, %s (downloads %d)", code, res, msg, p.g.downloads.Load()-downloads)
	}
	if after, _ := os.ReadFile(lockFileName); !bytes.Equal(before, after) {
		t.Error("chain.lock changed although the download matched it")
	}
	if err := checkCachedTool(p.home, p.toolDir(), "Kampfkarren/selene@0.32.0"); err != nil {
		t.Errorf("checkCachedTool after install = %v", err)
	}

	// A receipt for another platform (a shared home folder) says nothing here.
	receipt.Platform = "plan9-mips"
	writeReceipt(p.home, p.toolDir(), receipt)
	if _, ok := readReceipt(p.home, p.toolDir()); ok {
		t.Error("a receipt for another platform was used")
	}
}

func TestToolDownloadCheckedAgainstGitHubDigest(t *testing.T) {
	home, _ := installTestHome(t)
	t.Chdir(t.TempDir())
	g := installNewFakeGitHub(t, "Kampfkarren/selene")
	asset := installSetupRelease(t, g, "0.32.0", "selene")
	got := lockSHA(g.files[asset])
	wrong := strings.Repeat("0", 64)

	g.digests = map[string]string{asset: "sha256:" + wrong}
	_, err := InstallToolDir("selene", "Kampfkarren/selene@0.32.0")
	var bad *verifyError
	if err == nil || !strings.Contains(err.Error(), wrong) || !strings.Contains(err.Error(), got) || !strings.Contains(err.Error(), "GitHub") {
		t.Fatalf("err = %v, want a mismatch naming both hashes", err)
	}
	if !errors.As(err, &bad) {
		t.Errorf("err is %T, want a verifyError", err)
	}
	if dirExists(filepath.Join(home, ".chainlink", "tools", "selene")) {
		t.Error("a download that differs from GitHub's digest was installed")
	}

	// GitHub writes the digest in either case; an asset with none is not checked.
	for _, digest := range []string{"sha256:" + strings.ToUpper(got), ""} {
		os.RemoveAll(filepath.Join(home, ".chainlink", "tools"))
		g.digests[asset] = digest
		if _, err := InstallToolDir("selene", "Kampfkarren/selene@0.32.0"); err != nil {
			t.Errorf("digest %q: %v", digest, err)
		}
	}
}

// The lock names the asset it pinned, so a later chainlink that would pick
// another asset of the release, or a release that gained one, changes nothing.
func TestLockPinsAssetByName(t *testing.T) {
	home, _ := installTestHome(t)
	t.Chdir(t.TempDir())
	g := installNewFakeGitHub(t, "o/tool")
	first := installSetupRelease(t, g, "1.0.0", "tool")
	second := installHostAsset("tool", ".zip")
	g.files[second] = installMakeZip(t, []installEntry{{Name: installBinName("tool"), Body: string(installELF), Mode: 0755}})
	g.tags["1.0.0"] = []string{first, second}

	l := &lockFile{}
	l.pinTool("o/tool@1.0.0", installReceipt{Tag: "1.0.0", Asset: second, SHA256: lockSHA(g.files[second])})
	if _, err := writeLockFile(lockFileName, l); err != nil {
		t.Fatal(err)
	}
	dir, err := InstallToolDir("tool", "o/tool@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if receipt, ok := readReceipt(home, dir); !ok || receipt.Asset != second {
		t.Errorf("installed from %+v, want the pinned asset %s", receipt, second)
	}

	// The pinned asset is gone from the release: nothing else is taken instead.
	os.RemoveAll(filepath.Join(home, ".chainlink", "tools"))
	g.tags["1.0.0"] = []string{first}
	_, err = InstallToolDir("tool", "o/tool@1.0.0")
	if err == nil || !strings.Contains(err.Error(), second) || !strings.Contains(err.Error(), "no asset of that name") {
		t.Errorf("err = %v", err)
	}
}

func TestLockWindowsExeAssets(t *testing.T) {
	// A pinned .exe is found by its exact name among its neighbours.
	assets := []GitHubAsset{
		{Name: "tool-windows-arm64.exe"},
		{Name: "tool-windows-amd64.exe.sha256"},
		{Name: "tool-windows-amd64.exe"},
		{Name: "TOOL-WINDOWS-AMD64.EXE"},
	}
	got, err := (&downloadPin{asset: "tool-windows-amd64.exe"}).selectAsset(assets)
	if err != nil || got != &assets[2] {
		t.Errorf("selectAsset = %+v, %v", got, err)
	}

	// A raw .exe asset is checked against the lock like an archive is.
	home, _ := installTestHome(t)
	t.Chdir(t.TempDir())
	g := installNewFakeGitHub(t, "o/tool")
	exe := installHostAsset("tool", ".exe")
	g.tags["1.0.0"] = []string{exe + ".sha256", exe}
	g.files[exe] = append([]byte("MZ"), installELF...)

	l := &lockFile{}
	l.pinTool("o/tool@1.0.0", installReceipt{Tag: "1.0.0", Asset: exe, SHA256: strings.Repeat("f", 64)})
	writeLockFile(lockFileName, l)
	if _, err := InstallToolDir("tool", "o/tool@1.0.0"); err == nil || !strings.Contains(err.Error(), exe) {
		t.Errorf("mismatching .exe: err = %v", err)
	}
	if dirExists(filepath.Join(home, ".chainlink", "tools", "tool")) {
		t.Error("the mismatching .exe was installed")
	}

	l.pinTool("o/tool@1.0.0", installReceipt{Tag: "1.0.0", Asset: exe, SHA256: lockSHA(g.files[exe])})
	writeLockFile(lockFileName, l)
	dir, err := InstallToolDir("tool", "o/tool@1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !installExists(filepath.Join(dir, installBinName("tool"))) {
		t.Errorf("%s not installed as %s", exe, installBinName("tool"))
	}

	// ChainLink's own Windows binary in a checksum file, as sha256sum writes
	// it in binary mode and with CRLF line endings.
	sum := strings.Repeat("ab", 32)
	sums := parseSHA256Sums([]byte(sum + " *chainlink-windows-amd64.exe\r\n" +
		strings.ToUpper(sum) + "  chainlink-linux-amd64\r\n" + "not a checksum line\r\n" + "abc  short-hash\r\n"))
	if len(sums) != 2 || sums[chainlinkReleaseAsset("windows", "amd64")] != sum || sums["chainlink-linux-amd64"] != sum {
		t.Errorf("parseSHA256Sums = %v", sums)
	}
}

// The tool proxy and check get a tool's binary through toolBinary.
func TestToolBinaryChecksLock(t *testing.T) {
	p := newLockTestProject(t)
	const spec = "Kampfkarren/selene@0.32.0"
	wrong := strings.Repeat("7", 64)
	pin := func(hash string) {
		l := &lockFile{}
		l.pinTool(spec, installReceipt{Tag: "0.32.0", Asset: p.asset, SHA256: hash})
		if _, err := writeLockFile(lockFileName, l); err != nil {
			t.Fatal(err)
		}
	}

	// The auto-install of a missing tool is checked against the lock.
	pin(wrong)
	if _, err := toolBinary(spec, "selene"); err == nil || !strings.Contains(err.Error(), wrong) || !strings.Contains(err.Error(), lockSHA(p.g.files[p.asset])) {
		t.Fatalf("auto-install against a wrong pin: err = %v", err)
	}
	if dirExists(p.toolDir()) {
		t.Fatal("the tool was installed although it does not match the lock")
	}

	pin(lockSHA(p.g.files[p.asset]))
	bin, err := toolBinary(spec, "selene")
	if err != nil || filepath.Base(bin) != installBinName("selene") {
		t.Fatalf("toolBinary = %q, %v", bin, err)
	}

	// The lock changes under a cached copy: it is not run until install has
	// fetched the pinned file.
	pin(wrong)
	if _, err := toolBinary(spec, "selene"); err == nil || !strings.Contains(err.Error(), "chainlink install") {
		t.Errorf("cached copy that differs from the lock: err = %v", err)
	}

	// A copy nothing is known about still runs; install is what checks those.
	os.RemoveAll(filepath.Join(p.home, ".chainlink", "receipts"))
	requests := p.g.requests.Load()
	if _, err := toolBinary(spec, "selene"); err != nil {
		t.Errorf("cached copy without a receipt: %v", err)
	}
	if p.g.requests.Load() != requests {
		t.Error("running a cached tool made a request")
	}
}

func TestAddAndRemoveKeepLockInSync(t *testing.T) {
	p := newLockTestProject(t)
	if code, _, msg := p.install(t, "--yes"); code != exitOK {
		t.Fatalf("install: %s", msg)
	}

	if err := handleRemove("Knit"); err != nil {
		t.Fatal(err)
	}
	lock := lockMustRead(t)
	if len(lock.Packages) != 0 || len(lock.Tools) != 1 {
		t.Errorf("after remove: %+v", lock)
	}

	// Adding it back pins it from the cache, which knows what it was built from.
	requests := p.w.requests.Load()
	if err := handleAdd([]string{"sleitnick/knit@1.7.0"}); err != nil {
		t.Fatal(err)
	}
	if hash, ok := lockMustRead(t).packagePin("sleitnick/knit@1.7.0"); !ok || hash != lockSHA(p.w.pkgs["sleitnick/knit/1.7.0"]) {
		t.Errorf("after add: pin = %q, %v", hash, ok)
	}
	if p.w.requests.Load() != requests {
		t.Error("add downloaded something")
	}

	// A new version replaces the old pin; add does not download, so the new
	// one is pinned by the next install.
	if err := handleAdd([]string{"Kampfkarren/selene@0.33.0"}); err != nil {
		t.Fatal(err)
	}
	if lock := lockMustRead(t); len(lock.Tools) != 0 {
		t.Errorf("stale tool pin kept: %+v", lock.Tools)
	}

	// Without a lock file and with nothing to pin, none appears.
	os.Remove(lockFileName)
	p.clearCache(t)
	if err := handleAdd([]string{"sleitnick/signal@2.0.0"}); err != nil {
		t.Fatal(err)
	}
	if fileExists(lockFileName) {
		t.Error("add created an empty chain.lock")
	}
}

func TestPlaceInstallReplaces(t *testing.T) {
	root := t.TempDir()
	staging := filepath.Join(root, "staging")
	dest := filepath.Join(root, "tools", "x", "1.0.0")
	fresh := func(body string) string {
		src := filepath.Join(staging, "contents")
		os.RemoveAll(staging)
		installWriteFile(t, filepath.Join(src, "f"), []byte(body), 0644)
		return src
	}

	if err := placeInstall(fresh("one"), dest, staging, true); err != nil {
		t.Fatal(err)
	}
	// Without replace, a copy that is already there is kept.
	if err := placeInstall(fresh("two"), dest, staging, false); err != nil {
		t.Fatal(err)
	}
	if got := installReadFile(t, filepath.Join(dest, "f")); got != "one" {
		t.Errorf("kept copy = %q", got)
	}
	if err := placeInstall(fresh("three"), dest, staging, true); err != nil {
		t.Fatal(err)
	}
	if got := installReadFile(t, filepath.Join(dest, "f")); got != "three" {
		t.Errorf("replaced copy = %q", got)
	}
	if got := installReadFile(t, filepath.Join(staging, "replaced", "f")); got != "one" {
		t.Errorf("old copy was not moved to staging: %q", got)
	}
}

func TestUpdateVerifiesSHA256SUMS(t *testing.T) {
	assetName := chainlinkReleaseAsset(runtime.GOOS, runtime.GOARCH)
	update := func(t *testing.T) (code int, res updateResult, msg, warnings string) {
		t.Helper()
		var out, errOut string
		warnings = captureStderr(t, func() { code, out, errOut = runCLI(t, "update", "--json") })
		var e jsonError
		if code == exitOK {
			oneJSONLine(t, out, &res)
		} else {
			oneJSONLine(t, errOut, &e)
		}
		return code, res, e.Error, warnings
	}
	installed := func(home string) bool {
		return fileExists(filepath.Join(home, ".chainlink", "bin", chainlinkBinaryName(runtime.GOOS)))
	}

	t.Run("match", func(t *testing.T) {
		home, f, _ := updateTestSetup(t, "v0.2.2", "v0.3.0")
		sum := lockSHA(f.files[assetName])
		f.files[sumsAssetName] = []byte(strings.Repeat("0", 64) + "  chainlink-plan9-mips\n" + sum + "  " + assetName + "\n")
		f.digests = map[string]string{assetName: "sha256:" + sum}
		code, res, msg, warnings := update(t)
		if code != exitOK || !installed(home) {
			t.Fatalf("code %d: %s", code, msg)
		}
		if res.SHA256 != sum || len(res.VerifiedBy) != 2 || res.VerifiedBy[0] != sumsAssetName || res.VerifiedBy[1] != "github-digest" {
			t.Errorf("result = %+v", res)
		}
		if strings.Contains(warnings, "has no "+sumsAssetName) || strings.Contains(warnings, "not verified") {
			t.Errorf("warned although the download was checked: %q", warnings)
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		home, f, selfInstalls := updateTestSetup(t, "v0.2.2", "v0.3.0")
		want, got := strings.Repeat("5", 64), lockSHA(f.files[assetName])
		f.files[sumsAssetName] = []byte(want + "  " + assetName + "\n")
		code, _, msg, _ := update(t)
		if code != exitFailure || !strings.Contains(msg, want) || !strings.Contains(msg, got) || !strings.Contains(msg, sumsAssetName) {
			t.Errorf("code %d, error %q", code, msg)
		}
		if installed(home) || len(*selfInstalls) != 0 {
			t.Error("a binary that differs from SHA256SUMS was installed")
		}
	})

	t.Run("binary not listed", func(t *testing.T) {
		home, f, _ := updateTestSetup(t, "v0.2.2", "v0.3.0")
		f.files[sumsAssetName] = []byte(strings.Repeat("5", 64) + "  chainlink-plan9-mips\n")
		code, _, msg, _ := update(t)
		if code != exitFailure || !strings.Contains(msg, "does not list "+assetName) || installed(home) {
			t.Errorf("code %d, error %q, installed %v", code, msg, installed(home))
		}
	})

	// Every release before the sums file was published.
	t.Run("no sums file", func(t *testing.T) {
		home, _, _ := updateTestSetup(t, "v0.2.2", "v0.3.0")
		code, res, msg, warnings := update(t)
		if code != exitOK || !installed(home) {
			t.Fatalf("code %d: %s", code, msg)
		}
		if len(res.VerifiedBy) != 0 || res.SHA256 == "" {
			t.Errorf("result = %+v", res)
		}
		if !strings.Contains(warnings, "has no "+sumsAssetName) || !strings.Contains(warnings, "not verified") {
			t.Errorf("warnings = %q", warnings)
		}
	})

	t.Run("no sums file, digest only", func(t *testing.T) {
		home, f, _ := updateTestSetup(t, "v0.2.2", "v0.3.0")
		f.digests = map[string]string{assetName: "sha256:" + lockSHA(f.files[assetName])}
		code, res, _, warnings := update(t)
		if code != exitOK || !installed(home) || len(res.VerifiedBy) != 1 || res.VerifiedBy[0] != "github-digest" {
			t.Errorf("code %d, result %+v", code, res)
		}
		if !strings.Contains(warnings, "has no "+sumsAssetName) {
			t.Errorf("warnings = %q", warnings)
		}

		f.digests[assetName] = "sha256:" + strings.Repeat("6", 64)
		os.RemoveAll(filepath.Join(home, ".chainlink", "bin"))
		if code, _, msg, _ := update(t); code != exitFailure || !strings.Contains(msg, "GitHub") || installed(home) {
			t.Errorf("digest mismatch: code %d, error %q", code, msg)
		}
	})
}

func TestBundledLuneCheckedAgainstBuiltInDigests(t *testing.T) {
	home, _ := installTestHome(t)
	t.Chdir(t.TempDir())
	setBundledLuneVersion(t, "0.11.2")
	g := installNewFakeGitHub(t, "lune-org/lune")
	asset := installHostAsset("lune-0.11.2", ".zip")
	g.tags["v0.11.2"] = []string{asset}
	g.files[asset] = installMakeZip(t, []installEntry{{Name: installBinName("lune"), Body: string(installELF), Mode: 0755}})
	got := lockSHA(g.files[asset])
	luneDir := filepath.Join(home, ".chainlink", "tools", "lune", "0.11.2")

	setDigests := func(v string) {
		old := bundledLuneDigests
		bundledLuneDigests = v
		t.Cleanup(func() { bundledLuneDigests = old })
	}

	wrong := strings.Repeat("3", 64)
	setDigests("other.zip=" + got + "," + asset + "=" + wrong)
	if err := installBundledLune(); err == nil || !strings.Contains(err.Error(), wrong) || !strings.Contains(err.Error(), got) {
		t.Errorf("wrong digest: err = %v", err)
	}
	// An asset added to the release after the build is not one of them.
	setDigests("other.zip=" + got)
	if err := installBundledLune(); err == nil || !strings.Contains(err.Error(), "not one of the release assets") {
		t.Errorf("unlisted asset: err = %v", err)
	}
	if dirExists(luneDir) {
		t.Fatal("a Lune that failed the check was installed")
	}

	setDigests("other.zip=" + wrong + "," + asset + "=" + got)
	if err := installBundledLune(); err != nil {
		t.Fatal(err)
	}
	if _, err := findToolBinary(luneDir, "lune", runtime.GOOS); err != nil {
		t.Error(err)
	}
	// The digests are for the bundled release only.
	if bundledLuneAssets("lune-org/lune@0.10.0") != nil || bundledLuneAssets("Kampfkarren/selene@0.11.2") != nil {
		t.Error("built-in Lune digests applied to another spec")
	}
}
