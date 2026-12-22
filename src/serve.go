package main

import (
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	"github.com/fsnotify/fsnotify"
)

//go:embed bootstrap/*.luau
var bootstrapFS embed.FS

// longPollTimeout is a var so tests can shorten it.
var longPollTimeout = 20 * time.Second

const (
	debounceWindow = 75 * time.Millisecond
	reloadDebounce = 500 * time.Millisecond
	maxQueueLen    = 10000
	configFileName = "chainlink.json"
	chainTomlName  = "chain.toml"
	packageSrcDir  = "src"
	pkgPrefix      = "~pkg/" // namespace for package rel paths
)

// ---------- Config ----------

type RootMapping struct {
	Dir     string `json:"dir"`
	Target  string `json:"target"`
	Package bool   `json:"package,omitempty"` // Dir is the Target instance itself, like an installed package
}

type GlobalPackageMapping struct {
	PackageName string `json:"package"` // disk path under ~/.chainlink/packages
	Target      string `json:"target"`  // e.g. "ReplicatedStorage.packages.razorinput"
}

type ProjectConfig struct {
	Port             int                    `json:"port"`
	Token            string                 `json:"token"`
	Roots            []RootMapping          `json:"roots"`
	Packages         []GlobalPackageMapping `json:"packages"`
	DisableBootstrap bool                   `json:"-"` // from chain.toml only
}

// bootstrapScripts maps a root dir to its embedded init script.
var bootstrapScripts = map[string]struct {
	File  string
	Class string
}{
	"server": {"bootstrap/init.server.luau", "Script"},
	"client": {"bootstrap/init.client.luau", "LocalScript"},
}

type ChainToml struct {
	Package          struct{ Name string } `toml:"Package"`
	Packages         map[string]string     `toml:"Packages"`
	DisableBootstrap bool                  `toml:"DisableBootstrap"`
}

// isBootstrapped reports whether a root dir is parented under an embedded init script.
func isBootstrapped(cfg ProjectConfig, dir string) bool {
	if cfg.DisableBootstrap {
		return false
	}
	_, ok := bootstrapScripts[dir]
	return ok
}

func addLuauHeader(source string) string {
	if strings.HasPrefix(source, "--!strict") {
		return source
	}
	return "--!strict\n--!native\n--!optimize 2\n" + source
}

func packagesBase() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".chainlink", "packages")
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isUnder(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// findPackageDir tries common on-disk layouts for "scope/name" + version.
func findPackageDir(name, version string) string {
	candidates := []string{
		strings.ReplaceAll(name, "/", "_") + "/" + version,
		name + "/" + version,
		shortName(name) + "/" + version,
		strings.ReplaceAll(name, "/", "_") + "@" + version,
	}
	for _, c := range candidates {
		if dirExists(filepath.Join(packagesBase(), filepath.FromSlash(c))) {
			return c
		}
	}
	return candidates[0]
}

// withSrc returns "<p>/src" if it exists, otherwise p (copy the root).
func withSrc(p string) string {
	p = strings.Trim(filepath.ToSlash(p), "/")
	if strings.HasSuffix(p, "/"+packageSrcDir) {
		return p
	}
	if dirExists(filepath.Join(packagesBase(), filepath.FromSlash(p), packageSrcDir)) {
		return p + "/" + packageSrcDir
	}
	return p
}

// splitTarget: "ReplicatedStorage.packages.razorinput" -> ("ReplicatedStorage.packages", "razorinput")
func splitTarget(t string) (parent, name string) {
	i := strings.LastIndex(t, ".")
	if i < 0 {
		return "", t
	}
	return t[:i], t[i+1:]
}

func defaultConfig() ProjectConfig {
	return ProjectConfig{
		Port: 8013,
		Roots: []RootMapping{
			{Dir: "client", Target: "StarterPlayer.StarterPlayerScripts"},
			{Dir: "server", Target: "ServerScriptService"},
			{Dir: "shared", Target: "ReplicatedStorage.shared"},
			{Dir: "first", Target: "ReplicatedFirst"},
			{Dir: "scene", Target: "Workspace"},
			{Dir: "prefab", Target: "ServerStorage"},
		},
	}
}

func loadConfig() ProjectConfig {
	cfg := defaultConfig()

	if data, err := os.ReadFile(configFileName); err == nil {
		var file ProjectConfig
		if err := json.Unmarshal(data, &file); err != nil {
			serveWarnf("%s is invalid: %v", configFileName, err)
		} else {
			if file.Port != 0 {
				cfg.Port = file.Port
			}
			if file.Token != "" {
				cfg.Token = file.Token
			}
			if len(file.Roots) > 0 {
				cfg.Roots = file.Roots
			}
			for i, r := range cfg.Roots {
				if r.Package && !strings.Contains(r.Target, ".") {
					serveWarnf("root %s/ has \"package\": true but target %q has no parent, so it is mapped as a plain root.", r.Dir, r.Target)
					cfg.Roots[i].Package = false
				}
			}
			cfg.Packages = file.Packages
		}
	}

	var tomlCfg ChainToml
	if _, err := toml.DecodeFile(chainTomlName, &tomlCfg); err == nil {
		cfg.DisableBootstrap = tomlCfg.DisableBootstrap
		for _, spec := range tomlCfg.Packages {
			name, version := spec, "latest"
			if i := strings.LastIndex(spec, "@"); i > 0 {
				name, version = spec[:i], spec[i+1:]
			}
			if short := shortName(name); short == "" || strings.Contains(short, ".") {
				serveWarnf("dependency %q has no usable instance name (empty or contains '.'), so it will not be synced.", spec)
				continue
			}
			cfg.Packages = append(cfg.Packages, GlobalPackageMapping{
				PackageName: findPackageDir(name, version),
				Target:      "ReplicatedStorage.packages." + shortName(name),
			})
		}
	} else if !os.IsNotExist(err) {
		serveWarnf("%s could not be parsed: %v", chainTomlName, err)
	}

	// Resolve src/root and dedupe.
	seen := map[string]bool{}
	var pkgs []GlobalPackageMapping
	for _, p := range cfg.Packages {
		p.PackageName = withSrc(p.PackageName)
		if seen[p.PackageName] {
			continue
		}
		seen[p.PackageName] = true
		pkgs = append(pkgs, p)
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].PackageName < pkgs[j].PackageName })
	cfg.Packages = pkgs

	if root, ok := packageRoot(cfg, tomlCfg.Package.Name); ok {
		cfg.Roots = append(cfg.Roots, root)
	}
	return cfg
}

// shortName: "scope/mylib" -> "mylib", the instance name under ReplicatedStorage.packages.
func shortName(name string) string {
	return strings.TrimSpace(name[strings.LastIndex(name, "/")+1:])
}

// packageRoot maps src/ to ReplicatedStorage.packages.<name> when src/ holds a package
// entrypoint (init.luau) and no root or dependency already claims src/ or that target.
func packageRoot(cfg ProjectConfig, name string) (RootMapping, bool) {
	short := shortName(name)
	if short == "" || (!fileExists(filepath.Join(packageSrcDir, "init.luau")) && !fileExists(filepath.Join(packageSrcDir, "init.lua"))) {
		return RootMapping{}, false
	}
	if strings.Contains(short, ".") {
		serveWarnf("[Package] Name %q contains '.', so %s/ will not be synced as a package.", name, packageSrcDir)
		return RootMapping{}, false
	}
	for _, r := range cfg.Roots {
		dir := path.Clean(filepath.ToSlash(r.Dir))
		if dir == "." || dir == packageSrcDir || strings.HasPrefix(dir, packageSrcDir+"/") {
			return RootMapping{}, false
		}
	}
	target := "ReplicatedStorage.packages." + short
	for _, p := range cfg.Packages {
		if p.Target == target {
			serveWarnf("dependency %s also maps to %s, so %s/ will not be synced as a package.", p.PackageName, target, packageSrcDir)
			return RootMapping{}, false
		}
	}
	return RootMapping{Dir: packageSrcDir, Target: target, Package: true}, true
}

func pkgKey(p GlobalPackageMapping) string { return p.PackageName + "\x00" + p.Target }

// presentPackages filters to packages whose mapped folder exists on disk.
func presentPackages(cfg ProjectConfig) []GlobalPackageMapping {
	var out []GlobalPackageMapping
	for _, p := range cfg.Packages {
		if dirExists(filepath.Join(packagesBase(), filepath.FromSlash(p.PackageName))) {
			out = append(out, p)
		}
	}
	return out
}

// packageRootOf returns the package root rel path ("~pkg/...") that rel belongs to.
func packageRootOf(cfg ProjectConfig, rel string) (string, bool) {
	if !strings.HasPrefix(rel, pkgPrefix) {
		return "", false
	}
	inner := strings.TrimPrefix(rel, pkgPrefix)
	for _, p := range cfg.Packages {
		if inner == p.PackageName || strings.HasPrefix(inner, p.PackageName+"/") {
			return pkgPrefix + p.PackageName, true
		}
	}
	return "", false
}

// ---------- Events / Queue ----------

type Event struct {
	Seq          uint64   `json:"seq"`
	Op           string   `json:"op"`
	Path         string   `json:"path"`
	Target       string   `json:"target"`
	InstancePath []string `json:"instancePath"`
	ClassName    string   `json:"className,omitempty"`
	Source       string   `json:"source,omitempty"`
	ModelData    string   `json:"modelData,omitempty"` // base64-encoded model bytes
	ModelFormat  string   `json:"modelFormat,omitempty"`
	KeepChildren bool     `json:"keepChildren,omitempty"`
}

type ChangesResponse struct {
	SessionID string  `json:"sessionId"`
	Seq       uint64  `json:"seq"`
	Full      bool    `json:"full"`
	Events    []Event `json:"events"`
}

type Queue struct {
	mu        sync.Mutex
	sessionID string
	seq       uint64
	events    []Event
	notify    chan struct{}
}

func NewQueue() *Queue {
	return &Queue{
		sessionID: strconv.FormatInt(time.Now().UnixNano(), 36),
		notify:    make(chan struct{}),
	}
}

func (q *Queue) Push(evs ...Event) {
	if len(evs) == 0 {
		return
	}
	q.mu.Lock()
	for _, ev := range evs {
		q.seq++
		ev.Seq = q.seq
		q.events = append(q.events, ev)
	}
	if len(q.events) > maxQueueLen {
		q.events = q.events[len(q.events)-maxQueueLen:]
	}
	old := q.notify
	q.notify = make(chan struct{}) // fresh channel for future waiters
	q.mu.Unlock()
	close(old) // wake everyone waiting on the old one
}

func (q *Queue) Since(since uint64) (events []Event, latest uint64, ok bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if since > q.seq {
		return nil, q.seq, false
	}
	if len(q.events) == 0 || since == q.seq {
		return nil, q.seq, true
	}
	first := q.events[0].Seq
	if since < first-1 {
		return nil, q.seq, false
	}
	// Seqs are contiguous, so the tail can be sliced directly instead of scanned.
	tail := q.events[since-(first-1):]
	events = make([]Event, len(tail))
	copy(events, tail)
	return events, q.seq, true
}

func (q *Queue) Notify() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.notify
}

// ---------- Path classification ----------

type Classified struct {
	Target       string
	InstancePath []string
	ClassName    string
	IsInit       bool
	Syncable     bool
}

func mapPath(cfg ProjectConfig, rel string) (target string, base []string, rest string, bootstrapped bool, ok bool) {
	if strings.HasPrefix(rel, pkgPrefix) {
		inner := strings.TrimPrefix(rel, pkgPrefix)
		for _, p := range cfg.Packages {
			if inner == p.PackageName || strings.HasPrefix(inner, p.PackageName+"/") {
				parent, name := splitTarget(p.Target)
				return parent, []string{name}, strings.TrimPrefix(strings.TrimPrefix(inner, p.PackageName), "/"), false, true
			}
		}
		return "", nil, "", false, false
	}
	for _, r := range cfg.Roots {
		if rel == r.Dir || strings.HasPrefix(rel, r.Dir+"/") {
			rest := strings.TrimPrefix(strings.TrimPrefix(rel, r.Dir), "/")
			if r.Package {
				// src/ becomes the package instance itself, so src/init.luau is its ModuleScript.
				parent, name := splitTarget(r.Target)
				return parent, []string{name}, rest, false, true
			}
			if isBootstrapped(cfg, r.Dir) {
				// Everything in server/ or client/ lives under the embedded init script.
				return r.Target, []string{"init"}, rest, true, true
			}
			return r.Target, nil, rest, false, true
		}
	}
	return "", nil, "", false, false
}

func classify(cfg ProjectConfig, rel string, isDir bool) Classified {
	if rel == assetLockName && !isDir {
		return Classified{Target: "ReplicatedStorage", InstancePath: []string{assetModuleName}, ClassName: "ModuleScript", Syncable: true}
	}
	target, base, rest, bootstrapped, ok := mapPath(cfg, rel)
	if !ok {
		return Classified{}
	}
	// Never treat a bootstrapped root dir itself as an instance (it would map to the init script).
	if bootstrapped && rest == "" {
		return Classified{}
	}
	segs := append([]string{}, base...)
	if rest != "" {
		segs = append(segs, strings.Split(rest, "/")...)
	}

	if isDir {
		return Classified{Target: target, InstancePath: segs, ClassName: "Folder", Syncable: true}
	}
	if rest == "" {
		return Classified{}
	}

	file := segs[len(segs)-1]
	parent := append([]string{}, segs[:len(segs)-1]...)
	ext := strings.ToLower(filepath.Ext(file))
	stem := strings.TrimSuffix(file, filepath.Ext(file))

	var class string
	switch ext {
	case ".luau", ".lua":
		switch {
		case strings.HasSuffix(stem, ".server"):
			class, stem = "Script", strings.TrimSuffix(stem, ".server")
		case strings.HasSuffix(stem, ".client"):
			class, stem = "LocalScript", strings.TrimSuffix(stem, ".client")
		default:
			class = "ModuleScript"
		}
	case ".json":
		class = "ModuleScript"
	case ".txt":
		class = "StringValue"
	case ".rbxmx", ".rbxm":
		class = "Model"
	default:
		return Classified{}
	}

	if strings.EqualFold(stem, "init") {
		if len(parent) == 0 {
			return Classified{}
		}
		// A root-level init in server/ or client/ would overwrite the embedded bootstrap.
		if bootstrapped && len(parent) == len(base) {
			return Classified{}
		}
		// An init file becomes its folder's instance; siblings are naturally its children.
		return Classified{Target: target, InstancePath: parent, ClassName: class, IsInit: true, Syncable: true}
	}

	return Classified{Target: target, InstancePath: append(parent, stem), ClassName: class, Syncable: true}
}

func instanceKey(target string, path []string) string {
	return target + "\x00" + strings.Join(path, "\x00")
}

// claim reports whether rel may own the instance; first owner wins.
func (s *Server) claim(ev Event) bool {
	key := instanceKey(ev.Target, ev.InstancePath)
	s.mu.Lock()
	defer s.mu.Unlock()
	if owner, ok := s.owners[key]; ok && owner != ev.Path {
		if _, err := os.Stat(s.absPath(owner)); err == nil {
			serveWarnf("%s and %s both map to %s.%s; ignoring %s", owner, ev.Path, ev.Target, strings.Join(ev.InstancePath, "."), ev.Path)
			return false
		}
	}
	s.owners[key] = ev.Path
	return true
}

func (s *Server) release(ev Event) bool {
	key := instanceKey(ev.Target, ev.InstancePath)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owners[key] != ev.Path {
		return false // we never owned it; don't delete someone else's instance
	}
	delete(s.owners, key)
	return true
}

// ---------- Server ----------

type Server struct {
	root    string
	queue   *Queue
	watcher *fsnotify.Watcher

	cfgMu  sync.RWMutex
	cfg    ProjectConfig
	active []GlobalPackageMapping // packages currently synced (present on disk)

	reloadMu  sync.Mutex // serializes reloadPackages
	resolveMu sync.Mutex // serializes resolve so concurrent timers can't double-emit

	watchFailed sync.Map // abs path -> struct{}; watch errors are logged once per path

	mu          sync.Mutex
	known       map[string]bool
	pending     map[string]*time.Timer
	reloadTimer *time.Timer
	reloading   bool              // a chain.toml / package reload is scheduled or running
	owners      map[string]string // instanceKey -> rel path that owns it

	clientsMu sync.Mutex
	clients   map[string]*pluginClient // Studio plugins polling /changes, by client id
}

func (s *Server) conf() ProjectConfig {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

func (s *Server) activePackages() []GlobalPackageMapping {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.active
}

func (s *Server) relPath(abs string) (string, bool) {
	return syncRelPath(s.root, s.conf().Packages, abs)
}

// syncRelPath returns the path serve knows the file at abs by: relative to
// the project root, with forward slashes, or under pkgPrefix for a file in one
// of the project's installed packages. `chainlink expand` resolves its file
// the same way, so both classify and transform it alike.
func syncRelPath(root string, pkgs []GlobalPackageMapping, abs string) (string, bool) {
	base := packagesBase()
	if isUnder(base, abs) {
		rel, err := filepath.Rel(base, abs)
		if err != nil {
			return "", false
		}
		rel = filepath.ToSlash(rel)
		for _, p := range pkgs {
			if rel == p.PackageName || strings.HasPrefix(rel, p.PackageName+"/") {
				return pkgPrefix + rel, true
			}
		}
		return "", false
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func (s *Server) absPath(rel string) string {
	if strings.HasPrefix(rel, pkgPrefix) {
		return filepath.Join(packagesBase(), filepath.FromSlash(strings.TrimPrefix(rel, pkgPrefix)))
	}
	return filepath.Join(s.root, filepath.FromSlash(rel))
}

func (s *Server) fileEvent(rel string, op string) (Event, bool) {
	cfg := s.conf()
	c := classify(cfg, rel, false)
	if !c.Syncable {
		if op != "DELETE" {
			warnRootInit(cfg, rel)
		}
		return Event{}, false
	}
	ev := Event{Op: op, Path: rel, Target: c.Target, InstancePath: c.InstancePath, ClassName: c.ClassName}
	if op == "DELETE" {
		ev.KeepChildren = c.IsInit
		if !c.IsInit {
			// File merged with a sibling folder of the same name: turn the
			// instance back into a Folder instead of destroying the folder's contents.
			sibling := filepath.Join(filepath.Dir(s.absPath(rel)), c.InstancePath[len(c.InstancePath)-1])
			if dirExists(sibling) {
				ev.KeepChildren = true
			}
		}
		return ev, true
	}
	data, err := os.ReadFile(s.absPath(rel))
	if err != nil {
		return Event{}, false
	}
	if rel == assetLockName {
		if ev.Source, err = assetModuleSource(data); err != nil {
			serveWarnf("%v", err)
			return Event{}, false
		}
		return ev, true
	}
	source := string(data)
	lower := strings.ToLower(rel)
	if strings.HasSuffix(lower, ".luau") || strings.HasSuffix(lower, ".lua") {
		source = parseScript(cfg, source, rel)
	}
	if strings.HasSuffix(lower, ".json") {
		source = jsonSource(data)
	}
	if strings.HasSuffix(lower, ".rbxmx") || strings.HasSuffix(lower, ".rbxm") {
		// Model bytes are not script text: base64 preserves binary .rbxm bytes
		// across the JSON/HTTP boundary without invalid-UTF8 replacement.
		ev.ModelData = base64.StdEncoding.EncodeToString(data)
		ev.ModelFormat = strings.TrimPrefix(strings.ToLower(filepath.Ext(rel)), ".")
		return ev, true
	}
	ev.Source = source
	return ev, true
}

// rootInit reports whether rel is an init file at the top of a root folder
// (server/init.server.luau, shared/init.luau), and that root's target.
// classify never syncs such a file, with the bootstrap on or off: an init file
// becomes its folder's instance, and the folder here is the root's target
// itself or, in a bootstrapped root, the embedded init script. A package root
// is the exception: its init is the package's instance.
func rootInit(cfg ProjectConfig, rel string) (target string, bootstrapped, ok bool) {
	target, base, rest, bootstrapped, mapped := mapPath(cfg, rel)
	if !mapped || rest == "" || strings.Contains(rest, "/") {
		return "", false, false
	}
	if !bootstrapped && len(base) > 0 {
		return "", false, false // package root
	}
	ext := strings.ToLower(filepath.Ext(rest))
	switch ext {
	case ".luau", ".lua", ".json", ".txt", ".rbxmx", ".rbxm":
	default:
		return "", false, false
	}
	stem := rest[:len(rest)-len(ext)]
	if ext == ".luau" || ext == ".lua" {
		stem = strings.TrimSuffix(strings.TrimSuffix(stem, ".server"), ".client")
	}
	if !strings.EqualFold(stem, "init") {
		return "", false, false
	}
	return target, bootstrapped, true
}

// warnRootInit says why a root-level init file is not synced and what to do
// about it. Turning the bootstrap off does not sync it (see rootInit).
func warnRootInit(cfg ProjectConfig, rel string) {
	target, bootstrapped, ok := rootInit(cfg, rel)
	if !ok {
		return
	}
	dir := relParent(rel)
	if bootstrapped {
		serveWarnf("%s is not synced: %s/ already has an init script, ChainLink's embedded bootstrap. Give the file another name to sync it.", rel, dir)
		return
	}
	serveWarnf("%s is not synced: an init file becomes its folder, and %s/ is %s itself. Give the file another name, or move it into a subfolder.", rel, dir, target)
}

// removeDir emits deletes for a removed directory. If a file outside the
// directory still owns the same instance (file+folder merge), only the folder's
// direct children are removed so the file's instance survives and "unmerges".
func (s *Server) removeDir(rel string, children []string, childIsDir map[string]bool) {
	cfg := s.conf()
	c := classify(cfg, rel, true)
	key := instanceKey(c.Target, c.InstancePath)

	// Everything inside the folder is gone, so release what its files owned.
	s.mu.Lock()
	owner, hasOwner := s.owners[key]
	for k, o := range s.owners {
		if strings.HasPrefix(o, rel+"/") {
			delete(s.owners, k)
		}
	}
	s.mu.Unlock()
	if !c.Syncable {
		return
	}

	merged := false
	if hasOwner && owner != rel && !strings.HasPrefix(owner, rel+"/") {
		_, err := os.Stat(s.absPath(owner))
		merged = err == nil
	}

	if !merged {
		evs := []Event{{Op: "DELETE", Path: rel, Target: c.Target, InstancePath: c.InstancePath}}
		evs = append(evs, s.promoteShadowed(rel, relParent(rel), c.Target, c.InstancePath)...)
		s.queue.Push(evs...)
		log.Printf("%s %s/", logTag("DELETE"), rel)
		return
	}

	// Destroying a direct child destroys its descendants, so only those are sent.
	sort.Strings(children)
	seen := map[string]bool{key: true} // never touch the surviving file's instance
	var evs []Event
	for _, child := range children {
		if strings.Contains(child[len(rel)+1:], "/") {
			continue
		}
		var ev Event
		if childIsDir[child] {
			cc := classify(cfg, child, true)
			if !cc.Syncable {
				continue
			}
			ev = Event{Op: "DELETE", Path: child, Target: cc.Target, InstancePath: cc.InstancePath}
		} else if fe, ok := s.fileEvent(child, "DELETE"); ok {
			ev = fe
		} else {
			continue
		}
		if k := instanceKey(ev.Target, ev.InstancePath); !seen[k] {
			seen[k] = true
			evs = append(evs, ev)
		}
	}
	s.queue.Push(evs...)
	log.Printf("%s %s/ removed from %s (%d children)", logTag("UNMERGE"), rel, owner, len(evs))
}

// relParent returns the parent of a slash-separated rel path ("" at the top).
func relParent(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[:i]
	}
	return ""
}

// promoteShadowed looks for another file that maps to the instance a removed
// path owned (e.g. foo.lua shadowed by foo.luau, or foo.luau shadowed by
// foo/init.luau) and returns a CREATE for the first one, which now owns it.
// instDir is the rel dir holding the instance's name entries. gone's own dir is
// searched too, since a package root's init sits in a dir with no instDir.
func (s *Server) promoteShadowed(gone, instDir, target string, instPath []string) []Event {
	if len(instPath) == 0 {
		return nil
	}
	cfg := s.conf()
	key := instanceKey(target, instPath)
	name := instPath[len(instPath)-1]
	var dirs []string
	if instDir != "" {
		dirs = append(dirs, instDir, instDir+"/"+name)
	}
	if d := relParent(gone); d != "" && !slices.Contains(dirs, d) {
		dirs = append(dirs, d)
	}
	for _, dir := range dirs {
		entries, err := os.ReadDir(s.absPath(dir)) // sorted, so the pick is deterministic
		if err != nil {
			continue
		}
		for _, e := range entries {
			r := dir + "/" + e.Name()
			if e.IsDir() || r == gone {
				continue
			}
			c := classify(cfg, r, false)
			if !c.Syncable || instanceKey(c.Target, c.InstancePath) != key {
				continue
			}
			ev, ok := s.fileEvent(r, "CREATE")
			if !ok || !s.claim(ev) {
				continue
			}
			s.mu.Lock()
			s.known[r] = false
			s.mu.Unlock()
			log.Printf("%s %s now owns %s.%s", logTag("PROMOTE"), r, target, strings.Join(instPath, "."))
			return []Event{ev}
		}
	}
	return nil
}

// jsonToLuau renders decoded JSON as a Luau literal. Map keys are sorted so
// the same file always produces the same Source.
func jsonToLuau(v any) string {
	var b strings.Builder
	writeLuauValue(&b, v)
	return b.String()
}

func writeLuauValue(b *strings.Builder, v any) {
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteByte('[')
			writeLuauString(b, k)
			b.WriteString("] = ")
			writeLuauValue(b, t[k])
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('{')
		for i, val := range t {
			if i > 0 {
				b.WriteString(", ")
			}
			writeLuauValue(b, val)
		}
		b.WriteByte('}')
	case string:
		writeLuauString(b, t)
	case float64:
		b.WriteString(strconv.FormatFloat(t, 'g', -1, 64)) // same output as %g
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case nil:
		b.WriteString("nil")
	default:
		fmt.Fprintf(b, "%v", t)
	}
}

// writeLuauString quotes s with escapes the Luau lexer accepts (\xHH, \u{X}),
// unlike strconv.Quote, which emits Go-only \uXXXX / \UXXXXXXXX forms.
func writeLuauString(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r < 0x20 || r == 0x7f || (r == utf8.RuneError && size == 1):
			b.WriteString(`\x`)
			b.WriteByte(hex[s[i]>>4])
			b.WriteByte(hex[s[i]&0xf])
		case r < utf8.RuneSelf || strconv.IsPrint(r):
			b.WriteString(s[i : i+size])
		default:
			fmt.Fprintf(b, `\u{%x}`, r)
		}
		i += size
	}
	b.WriteByte('"')
}

// walkFiles emits CREATE events for every syncable file under absDir.
// Reports whether an init file directly in absDir became the root instance.
func (s *Server) walkFiles(absDir string, out *[]Event) (rootInit bool) {
	cfg := s.conf()
	rootRel, _ := s.relPath(absDir)
	filepath.Walk(absDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			logWalkErr(p, err)
			return nil
		}
		if info.IsDir() {
			return nil
		}
		rel, ok := s.relPath(p)
		if !ok {
			return nil
		}
		if ev, ok := s.fileEvent(rel, "CREATE"); ok && s.claim(ev) {
			*out = append(*out, ev)
			if c := classify(cfg, rel, false); c.IsInit && relParent(rel) == rootRel {
				rootInit = true
			}
		}
		return nil
	})
	return rootInit
}

func sortByDepth(evs []Event) {
	sort.SliceStable(evs, func(i, j int) bool {
		return len(evs[i].InstancePath) < len(evs[j].InstancePath)
	})
}

// packageEvents builds an ordered CREATE batch for one package.
func (s *Server) packageEvents(p GlobalPackageMapping) []Event {
	rel := pkgPrefix + p.PackageName
	var evs []Event
	if !s.walkFiles(s.absPath(rel), &evs) {
		c := classify(s.conf(), rel, true)
		evs = append(evs, Event{Op: "CREATE", Path: rel, Target: c.Target, InstancePath: c.InstancePath, ClassName: "Folder"})
	}
	sortByDepth(evs)
	return evs
}

func (s *Server) snapshot() []Event {
	s.mu.Lock()
	s.owners = map[string]string{}
	s.mu.Unlock()

	cfg := s.conf()
	out := bootstrapEvents(cfg) // depth 1, so they sort before their children
	if ev, ok := s.fileEvent(assetLockName, "CREATE"); ok && s.claim(ev) {
		out = append(out, ev)
	}
	for _, r := range cfg.Roots {
		absDir := filepath.Join(s.root, r.Dir)
		if !s.walkFiles(absDir, &out) && r.Package && dirExists(absDir) {
			// Without an init file the package root is still a Folder, like packageEvents.
			c := classify(cfg, r.Dir, true)
			out = append(out, Event{Op: "CREATE", Path: r.Dir, Target: c.Target, InstancePath: c.InstancePath, ClassName: "Folder"})
		}
	}
	for _, p := range s.activePackages() {
		out = append(out, s.packageEvents(p)...)
	}
	sortByDepth(out)
	return out
}

// bootstrapEvents returns CREATE events for the embedded init scripts of every bootstrapped root.
func bootstrapEvents(cfg ProjectConfig) []Event {
	var out []Event
	for _, r := range cfg.Roots {
		if !isBootstrapped(cfg, r.Dir) {
			continue
		}
		bs := bootstrapScripts[r.Dir]
		data, err := bootstrapFS.ReadFile(bs.File)
		if err != nil {
			serveWarnf("could not read embedded bootstrap file %s: %v", bs.File, err)
			continue
		}
		out = append(out, Event{
			Op:           "CREATE",
			Path:         bs.File,
			Target:       r.Target,
			InstancePath: []string{"init"},
			ClassName:    bs.Class,
			Source:       addLuauHeader(string(data)),
		})
	}
	return out
}

func (s *Server) schedule(abs string) {
	rel, ok := s.relPath(abs)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, exists := s.pending[rel]; exists {
		t.Stop()
	}
	s.pending[rel] = time.AfterFunc(debounceWindow, func() { s.resolve(rel) })
}

func (s *Server) scheduleReload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reloadTimer != nil {
		s.reloadTimer.Stop()
	}
	s.reloading = true
	s.reloadTimer = time.AfterFunc(reloadDebounce, s.reloadPackages)
}

// resolve diffs rel against what's known and pushes the resulting events.
// Calls are serialized: two debounce timers for the same path firing together
// would otherwise both see it as unknown and push duplicate CREATEs.
func (s *Server) resolve(rel string) {
	s.resolveMu.Lock()
	defer s.resolveMu.Unlock()
	s.resolveLocked(rel)
}

func (s *Server) resolveLocked(rel string) {
	s.mu.Lock()
	delete(s.pending, rel)
	wasDir, wasKnown := s.known[rel]
	s.mu.Unlock()

	// Package roots appearing/disappearing are handled by reloadPackages,
	// so we don't double-emit CREATE/DELETE for whole packages here.
	if root, isPkg := packageRootOf(s.conf(), rel); isPkg {
		if rel == root || !dirExists(s.absPath(root)) {
			return
		}
	}

	abs := s.absPath(rel)
	info, err := os.Stat(abs)

	// --- removed ---
	if err != nil {
		if !wasKnown {
			return
		}
		var children []string
		childIsDir := map[string]bool{}
		s.mu.Lock()
		delete(s.known, rel)
		if wasDir {
			for k, isDir := range s.known {
				if strings.HasPrefix(k, rel+"/") {
					children = append(children, k)
					childIsDir[k] = isDir
					delete(s.known, k)
				}
			}
		}
		s.mu.Unlock()

		if wasDir {
			s.removeDir(rel, children, childIsDir)
			return
		}
		ev, ok := s.fileEvent(rel, "DELETE")
		if !ok || !s.release(ev) {
			return
		}
		// A file that was shadowed by this one (e.g. foo.lua next to foo.luau) takes over.
		instDir := relParent(rel)
		if classify(s.conf(), rel, false).IsInit {
			instDir = relParent(instDir)
		}
		s.queue.Push(append([]Event{ev}, s.promoteShadowed(rel, instDir, ev.Target, ev.InstancePath)...)...)
		log.Printf("%s %s", logTag("DELETE"), rel)
		return
	}

	// --- directory created/moved in ---
	if info.IsDir() {
		s.mu.Lock()
		s.known[rel] = true
		s.mu.Unlock()
		if wasKnown {
			return
		}
		s.watch(abs)
		filepath.Walk(abs, func(p string, fi os.FileInfo, err error) error {
			if err != nil {
				logWalkErr(p, err)
				return nil
			}
			if p == abs {
				return nil
			}
			r, ok := s.relPath(p)
			if !ok {
				return nil
			}
			if fi.IsDir() {
				s.watch(p)
				s.mu.Lock()
				s.known[r] = true
				s.mu.Unlock()
				return nil
			}
			s.resolveLocked(r)
			return nil
		})
		return
	}

	// --- file created/updated ---
	op := "UPDATE"
	if !wasKnown {
		op = "CREATE"
	}
	ev, ok := s.fileEvent(rel, op)
	if !ok || !s.claim(ev) {
		return
	}
	s.mu.Lock()
	s.known[rel] = false
	s.mu.Unlock()
	s.queue.Push(ev)
	log.Printf("%s %s -> %s.%s (%s)", logTag(op), rel, ev.Target, strings.Join(ev.InstancePath, "."), ev.ClassName)
}

// forget drops known entries and watches for a package root.
func (s *Server) forget(rootRel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, isDir := range s.known {
		if k == rootRel || strings.HasPrefix(k, rootRel+"/") {
			if isDir {
				s.watcher.Remove(s.absPath(k))
			}
			delete(s.known, k)
		}
	}
	for k, t := range s.pending {
		if k == rootRel || strings.HasPrefix(k, rootRel+"/") {
			t.Stop()
			delete(s.pending, k)
		}
	}
	for k, owner := range s.owners {
		if owner == rootRel || strings.HasPrefix(owner, rootRel+"/") {
			delete(s.owners, k)
		}
	}
}

// watchPackageAncestors watches the packages base and every existing folder on
// the way to each declared package, so installs/uninstalls/src changes are seen.
func (s *Server) watchPackageAncestors(cfg ProjectConfig) {
	base := packagesBase()
	if err := os.MkdirAll(base, 0o755); err != nil {
		serveWarnf("could not create %s: %v", base, err)
	}
	s.watch(base)
	for _, p := range cfg.Packages {
		cur := base
		for _, part := range strings.Split(p.PackageName, "/") {
			cur = filepath.Join(cur, part)
			if !dirExists(cur) {
				break
			}
			s.watch(cur)
		}
	}
}

// watch adds a directory to the watcher. Failures are logged once per path;
// they usually mean the OS watch limit is exhausted and that subtree won't sync.
func (s *Server) watch(abs string) error {
	if s.watcher == nil {
		return nil
	}
	err := s.watcher.Add(abs)
	if err != nil {
		if _, logged := s.watchFailed.LoadOrStore(abs, struct{}{}); !logged {
			serveWarnf("cannot watch %s: %v (changes there won't sync; %s)", abs, err, watchLimitHint())
		}
	}
	return err
}

func watchLimitHint() string {
	switch runtime.GOOS {
	case "linux":
		return "try raising fs.inotify.max_user_watches"
	case "darwin", "freebsd", "openbsd", "netbsd":
		return "try raising the open file limit with ulimit -n"
	default:
		return "check the OS file watch limits"
	}
}

// logWalkErr reports walk failures other than paths vanishing mid-walk.
func logWalkErr(p string, err error) {
	if !os.IsNotExist(err) {
		serveWarnf("cannot read %s: %v", p, err)
	}
}

// reloadPackages re-reads package config and diffs against what's synced.
func (s *Server) reloadPackages() {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	defer func() {
		s.mu.Lock()
		s.reloading = false
		s.mu.Unlock()
	}()

	fresh := loadConfig()

	s.cfgMu.Lock()
	oldCfg := s.cfg
	oldActive := s.active
	newCfg := oldCfg // roots/port/token require a restart
	if !slices.Equal(fresh.Roots, oldCfg.Roots) {
		serveWarnf("roots changed (%s or the %s/ package mapping); restart serve to apply them.", configFileName, packageSrcDir)
	}
	newCfg.Packages = fresh.Packages
	newCfg.DisableBootstrap = fresh.DisableBootstrap
	newActive := presentPackages(newCfg)
	s.cfg = newCfg
	s.active = newActive
	s.cfgMu.Unlock()

	s.watchPackageAncestors(newCfg)

	oldSet := map[string]bool{}
	for _, p := range oldActive {
		oldSet[pkgKey(p)] = true
	}
	newSet := map[string]bool{}
	for _, p := range newActive {
		newSet[pkgKey(p)] = true
	}

	var events []Event

	// Removals first so a version bump on the same target deletes before creating.
	for _, p := range oldActive {
		if newSet[pkgKey(p)] {
			continue
		}
		rel := pkgPrefix + p.PackageName
		c := classify(oldCfg, rel, true)
		events = append(events, Event{Op: "DELETE", Path: rel, Target: c.Target, InstancePath: c.InstancePath})
		s.forget(rel)
		log.Printf("%s %s -> %s", logTag("PKG REMOVE"), p.PackageName, p.Target)
	}

	for _, p := range newActive {
		if oldSet[pkgKey(p)] {
			continue
		}
		s.primeDir(s.absPath(pkgPrefix + p.PackageName))
		evs := s.packageEvents(p)
		events = append(events, evs...)
		log.Printf("%s %s -> %s (%d events)", logTag("PKG ADD"), p.PackageName, p.Target, len(evs))
	}

	if oldCfg.DisableBootstrap != newCfg.DisableBootstrap {
		events = append(events, s.bootstrapToggleEvents(oldCfg)...)
	}

	s.queue.Push(events...)
}

// bootstrapToggleEvents re-parents server/ and client/ after DisableBootstrap changes.
// Must be called after s.cfg has been updated.
func (s *Server) bootstrapToggleEvents(oldCfg ProjectConfig) []Event {
	newCfg := s.conf()
	var dels, creates []Event
	for _, r := range newCfg.Roots {
		if _, ok := bootstrapScripts[r.Dir]; !ok {
			continue
		}
		if isBootstrapped(oldCfg, r.Dir) {
			// Deleting the bootstrap script removes everything parented under it.
			dels = append(dels, Event{Op: "DELETE", Path: bootstrapScripts[r.Dir].File, Target: r.Target, InstancePath: []string{"init"}})
		} else if entries, err := os.ReadDir(filepath.Join(s.root, r.Dir)); err == nil {
			for _, e := range entries {
				rel := r.Dir + "/" + e.Name()
				if c := classify(oldCfg, rel, e.IsDir()); c.Syncable {
					dels = append(dels, Event{Op: "DELETE", Path: rel, Target: c.Target, InstancePath: c.InstancePath})
				}
			}
		}
		s.walkFiles(filepath.Join(s.root, r.Dir), &creates)
	}
	creates = append(creates, bootstrapEvents(newCfg)...)
	sortByDepth(creates)
	state := "enabled"
	if newCfg.DisableBootstrap {
		state = "disabled"
	}
	log.Printf("%s %s, re-synced server/ and client/", logTag("BOOTSTRAP"), state)
	return append(dels, creates...)
}

func (s *Server) isConfigFile(abs string) bool {
	if filepath.Dir(abs) != s.root {
		return false
	}
	b := filepath.Base(abs)
	return b == chainTomlName || b == configFileName
}

func (s *Server) watchLoop() {
	base := packagesBase()
	for {
		select {
		case event, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			if event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) == 0 {
				continue
			}
			if s.isConfigFile(event.Name) {
				s.scheduleReload()
				continue
			}
			if isUnder(base, event.Name) {
				s.scheduleReload() // no-op if the package set didn't change
			}
			s.schedule(event.Name)
		case err, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			serveWarnf("watcher error: %v", err)
		}
	}
}

func (s *Server) primeDir(absDir string) {
	cfg := s.conf()
	filepath.Walk(absDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			logWalkErr(p, err)
			return nil
		}
		rel, ok := s.relPath(p)
		if !ok {
			return nil
		}
		if info.IsDir() {
			s.watch(p)
			s.mu.Lock()
			s.known[rel] = true
			s.mu.Unlock()
		} else if c := classify(cfg, rel, false); c.Syncable {
			s.mu.Lock()
			s.known[rel] = false
			s.mu.Unlock()
		}
		return nil
	})
}

func (s *Server) primeKnown() {
	if fileExists(s.absPath(assetLockName)) {
		s.mu.Lock()
		s.known[assetLockName] = false
		s.mu.Unlock()
	}
	for _, r := range s.conf().Roots {
		s.primeDir(filepath.Join(s.root, r.Dir))
	}
	for _, p := range s.activePackages() {
		s.primeDir(s.absPath(pkgPrefix + p.PackageName))
	}
}

// ---------- HTTP ----------

// isLoopbackHost reports whether a Host header names this machine. Rejecting
// anything else stops DNS-rebinding pages from reading the project via /changes.
func isLoopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	switch strings.ToLower(strings.Trim(host, "[]")) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if tok := s.conf().Token; tok != "" &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-ChainLink-Token")), []byte(tok)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.auth(s.handleHealth))
	mux.HandleFunc("/changes", s.auth(s.handleChanges))
	mux.HandleFunc("/status", s.auth(s.handleStatus))
	mux.HandleFunc("/locked", s.auth(s.handleLocked))
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "sessionId": s.queue.sessionID})
}

// handleChanges long-polls for events after ?since=<seq>.
// A missing/mismatched session or a gap in the queue returns a full snapshot.
// An empty poll blocks until an event arrives or longPollTimeout elapses.
func (s *Server) handleChanges(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	since, _ := strconv.ParseUint(q.Get("since"), 10, 64)
	session := q.Get("session")

	// Each poll tells us how far that plugin has got: it asks for changes
	// after the last batch it applied.
	client := q.Get("client")
	s.beginPoll(client, session == s.queue.sessionID, since, q.Get("error"))
	defer s.endPoll(client)

	sendFull := func() {
		// Read seq before snapshotting so nothing pushed during the walk is skipped.
		s.queue.mu.Lock()
		seq := s.queue.seq
		s.queue.mu.Unlock()
		writeJSON(w, ChangesResponse{
			SessionID: s.queue.sessionID,
			Seq:       seq,
			Full:      true,
			Events:    s.snapshot(),
		})
	}

	// Only a missing or different session means "I have nothing, give me everything".
	// since==0 with a matching session is a normal long poll on a fresh queue.
	if session != s.queue.sessionID {
		sendFull()
		return
	}

	deadline := time.NewTimer(longPollTimeout)
	defer deadline.Stop()

	for {
		// Grab the notify channel BEFORE checking the queue so a push between
		// the check and the wait can't be missed.
		notify := s.queue.Notify()

		events, latest, ok := s.queue.Since(since)
		if !ok {
			sendFull()
			return
		}
		if len(events) > 0 {
			writeJSON(w, ChangesResponse{SessionID: s.queue.sessionID, Seq: latest, Events: events})
			return
		}

		select {
		case <-notify:
			// Woken by a push; loop and re-check. If it was a spurious wake with
			// nothing new for us, we simply wait again on a fresh channel.
			continue
		case <-deadline.C:
			writeJSON(w, ChangesResponse{SessionID: s.queue.sessionID, Seq: latest, Events: []Event{}})
			return
		case <-r.Context().Done():
			return
		}
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write error: %v", err)
	}
}

// ---------- Entry ----------

// portFlags registers -p and --port on fs, both setting the returned value.
func portFlags(fs *flag.FlagSet, usage string) *int {
	port := new(int)
	fs.IntVar(port, "p", 0, usage)
	fs.IntVar(port, "port", 0, usage)
	return port
}

// checkPort rejects ports outside 1-65535; 0 means "not set".
func checkPort(port int) error {
	if port < 0 || port > 65535 {
		return fmt.Errorf("port %d is out of range (1-65535)", port)
	}
	return nil
}

// parseServeArgs reads `chainlink serve [-p <port>]`. A port of 0 means use chainlink.json's.
func parseServeArgs(args []string) (int, error) {
	fs := newFlags("serve", "[-p <port>]")
	port := portFlags(fs.FlagSet, "port to listen on (default: chainlink.json's port, or 8013)")
	if err := fs.Parse(args); err != nil {
		return 0, err
	}
	if err := fs.NoArgs(); err != nil {
		return 0, err
	}
	if err := checkPort(*port); err != nil {
		return 0, fs.Usagef("%v", err)
	}
	return *port, nil
}

// serveResult is the one line `chainlink serve --json` prints on stdout once
// it is listening; its log goes on to stderr. Start it in the background and
// read this line to know it is ready.
type serveResult struct {
	URL     string `json:"url"`
	Port    int    `json:"port"`
	Session string `json:"session"`
}

func serve(args []string) error {
	port, err := parseServeArgs(args)
	if err != nil {
		return err
	}
	cfg := loadConfig()
	if port != 0 {
		cfg.Port = port
	}

	root, err := os.Getwd()
	if err != nil {
		return err
	}

	for _, r := range cfg.Roots {
		if !dirExists(filepath.Join(root, r.Dir)) {
			serveWarnf("directory %s/ not found. It will be ignored until created.", r.Dir)
		}
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("failed to create watcher: %w", err)
	}
	defer watcher.Close()

	s := &Server{
		cfg:     cfg,
		active:  presentPackages(cfg),
		root:    root,
		queue:   NewQueue(),
		watcher: watcher,
		known:   map[string]bool{},
		pending: map[string]*time.Timer{},
		owners:  map[string]string{},
	}

	if err := s.watch(root); err != nil { // catches chain.toml / chainlink.json edits
		return fmt.Errorf("failed to watch %s: %w", root, err)
	}
	s.watchPackageAncestors(cfg) // catches installs/uninstalls under ~/.chainlink/packages
	s.primeKnown()
	go s.watchLoop()

	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		// Usually another serve (or app) has the port; Windows reports it as WSAEADDRINUSE.
		return listenError(fmt.Errorf("%w\nIs another chainlink serve running? Pick another port with: chainlink serve -p <port>", err))
	}
	if err := emitResult(serveResult{URL: "http://" + addr, Port: cfg.Port, Session: s.queue.sessionID}); err != nil {
		return err
	}
	log.Printf("%s on %s %s", paint(colorStderr, "Listening", sgrBold, sgrGreen), paint(colorStderr, "http://"+addr, sgrBold, sgrCyan), paint(colorStderr, "(session "+s.queue.sessionID+")", sgrDim))
	for _, r := range cfg.Roots {
		log.Printf("  %-8s -> %s", r.Dir+"/", r.Target)
	}
	for _, p := range cfg.Packages {
		abs := s.absPath(pkgPrefix + p.PackageName)
		status := "NOT INSTALLED (will sync when it appears)"
		if dirExists(abs) {
			var tmp []Event
			if s.walkFiles(abs, &tmp) {
				status = fmt.Sprintf("ModuleScript, %d files", len(tmp))
			} else {
				status = fmt.Sprintf("Folder (no init), %d files", len(tmp))
			}
		}
		log.Printf("  pkg %s -> %s  [%s]", abs, p.Target, status)
	}
	log.Println("Watching chain.toml and ~/.chainlink/packages for package changes.")
	log.Println("Press Ctrl+C to stop.")

	srv := &http.Server{Addr: addr, Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second}
	return srv.Serve(ln)
}
