package main

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// bundledSkillsFS holds the Claude Code skills `chainlink skills` installs,
// one folder per skill, first copied from
// github.com/Sawblade-Entertainment/skill-chainlink-suite, then renamed to
// chnlk-* and cut down to general Roblox development. Shipping them in the
// binary keeps them in step with the CLI they describe and works offline.
// "all:" keeps files whose names start with "." or "_", such as __init__.py.
//
//go:embed all:skills
var bundledSkillsFS embed.FS

// bundledSkills is the skills root. It is a variable so tests can swap in
// their own skills.
var bundledSkills = func() fs.FS {
	sub, err := fs.Sub(bundledSkillsFS, "skills")
	if err != nil {
		panic(err)
	}
	return sub
}()

// skillsOptions are the parsed arguments of `chainlink skills`.
type skillsOptions struct {
	Path    string
	Project bool
	Force   bool
	Names   []string
}

// parseSkillsArgs accepts --path, --project and --force anywhere among the
// skill names, so `chainlink skills chnlk-vide --project` works as well.
func parseSkillsArgs(args []string) (skillsOptions, error) {
	var o skillsOptions
	fs := newFlags("skills", "[names] [--project | --path <dir>] [--force]")
	fs.StringVar(&o.Path, "path", "", "install into this skills directory")
	fs.BoolVar(&o.Project, "project", false, "install into ./.claude/skills, add a ChainLink section to ./AGENTS.md, and make ./CLAUDE.md import it")
	fs.BoolVar(&o.Force, "force", false, "replace installed skills that differ from this version")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.Names = fs.Args()
	if o.Project && o.Path != "" {
		return o, fs.Usagef("use either --project or --path, not both")
	}
	return o, nil
}

// skillsTarget is the directory skill folders are installed into: --path,
// ./.claude/skills with --project, or ~/.claude/skills. A --path naming a
// .claude directory gets skills/ appended, since that is where Claude Code
// looks for them.
func skillsTarget(o skillsOptions, home, cwd string) string {
	switch {
	case o.Path != "":
		p := o.Path
		if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
			p = filepath.Join(home, p[1:])
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		p = filepath.Clean(p)
		if filepath.Base(p) == ".claude" {
			p = filepath.Join(p, "skills")
		}
		return p
	case o.Project:
		return filepath.Join(cwd, ".claude", "skills")
	}
	return filepath.Join(home, ".claude", "skills")
}

// skillFiles maps each file's path inside a skill folder (slash-separated) to
// its contents.
type skillFiles map[string][]byte

// skillIgnored reports whether a file is left out of a skill (Finder metadata).
func skillIgnored(rel string) bool {
	return path.Base(rel) == ".DS_Store"
}

// readSkills loads every skill in fsys: each top-level folder with a SKILL.md.
func readSkills(fsys fs.FS) (map[string]skillFiles, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	skills := map[string]skillFiles{}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		files, err := readSkillDir(fsys, name)
		if err != nil {
			return nil, err
		}
		if _, ok := files["SKILL.md"]; ok {
			skills[name] = files
		}
	}
	return skills, nil
}

// readSkillDir loads the regular files in the folder name of fsys.
func readSkillDir(fsys fs.FS, name string) (skillFiles, error) {
	files := skillFiles{}
	err := fs.WalkDir(fsys, name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel := strings.TrimPrefix(p, name+"/")
		if skillIgnored(rel) {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		files[rel] = data
		return err
	})
	return files, err
}

// skillDigest is a hash of a skill's file paths and contents, for recognising
// a copy that a released chainlink installed (see retiredSkills).
func skillDigest(files skillFiles) string {
	h := sha256.New()
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(files[rel]))
		h.Write(files[rel])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// skillMatches reports whether the skill installed at dir has exactly the
// files and contents in files. A symlinked skill is compared by what it
// points to.
func skillMatches(dir string, files skillFiles) (bool, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false, err
	}
	seen := 0
	mismatch := errors.New("mismatch")
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skillIgnored(rel) {
			return nil
		}
		want, ok := files[rel]
		if !ok || !d.Type().IsRegular() {
			return mismatch
		}
		seen++
		got, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return mismatch
		}
		return nil
	})
	if errors.Is(err, mismatch) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return seen == len(files), nil
}

// writeSkill writes files into a temp folder beside dest and renames it into
// place, so dest is never left half-written. An existing dest (only replaced
// with --force) is moved aside first and put back if the swap fails; a
// symlinked dest is replaced by a real folder without touching what it points to.
func writeSkill(dest string, files skillFiles) (err error) {
	parent, name := filepath.Dir(dest), filepath.Base(dest)
	tmp, err := os.MkdirTemp(parent, "."+name+".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(tmp)
		}
	}()
	if err := os.Chmod(tmp, 0755); err != nil {
		return err
	}

	for _, rel := range slices.Sorted(maps.Keys(files)) {
		target := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(target, files[rel], 0644); err != nil {
			return err
		}
	}

	if _, statErr := os.Lstat(dest); statErr != nil {
		return os.Rename(tmp, dest)
	}
	old, err := os.MkdirTemp(parent, "."+name+".old-*")
	if err != nil {
		return err
	}
	if err := os.Remove(old); err != nil {
		return err
	}
	if err := os.Rename(dest, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		if restoreErr := os.Rename(old, dest); restoreErr != nil {
			return fmt.Errorf("%w (the previous copy is at %s)", err, old)
		}
		return err
	}
	if err := os.RemoveAll(old); err != nil {
		warnf("could not remove the previous copy of %s at %s: %v", name, old, err)
	}
	return nil
}

// handleSkills installs the skills bundled with chainlink, or just the named ones.
// skillsResult is what `chainlink skills --json` prints.
type skillsResult struct {
	Target    string   `json:"target"` // the directory the skills went into
	Installed []string `json:"installed"`
	Replaced  []string `json:"replaced"`
	UpToDate  []string `json:"up_to_date"`
	// Skipped skills differ from this version (edited, or from another
	// release); --force replaces them.
	Skipped        []string `json:"skipped"`
	RetiredRemoved int      `json:"retired_removed"` // old-name skills removed
	RetiredKept    int      `json:"retired_kept"`    // old-name skills left because they were edited or are links
	// AgentsFile is what --project did to AGENTS.md: created, added, updated,
	// up_to_date or left_alone.
	AgentsFile string `json:"agents_file,omitempty"`
	// ClaudeFile is what --project did to CLAUDE.md so that it imports
	// AGENTS.md: created, added, up_to_date or left_alone.
	ClaudeFile string `json:"claude_file,omitempty"`
}

func handleSkills(args []string) error {
	o, err := parseSkillsArgs(args)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get home directory: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current working directory: %w", err)
	}
	res, err := installSkills(o, skillsTarget(o, home, cwd))
	if err != nil {
		return err
	}
	if o.Project {
		if res.AgentsFile, err = writeAgentsSection(cwd); err != nil {
			return err
		}
		if res.ClaudeFile, err = writeClaudeImport(cwd); err != nil {
			return err
		}
	}
	return emitResult(res)
}

// agentsTemplate is the ChainLink section `chainlink skills --project` puts in
// the project's AGENTS.md, for agents that read AGENTS.md and to tell any agent
// where the skills are.
//
//go:embed templates/AGENTS.md
var agentsTemplate string

const (
	agentsFileName    = "AGENTS.md"
	agentsStartMarker = "<!-- chainlink:start -->"
	agentsEndMarker   = "<!-- chainlink:end -->"
)

// writeAgentsSection creates dir/AGENTS.md with the ChainLink section, or
// adds the section to an existing AGENTS.md. A section already there (between
// the markers) is replaced, so it follows the installed chainlink version;
// the rest of the file is left as it is.
func writeAgentsSection(dir string) (string, error) {
	p := filepath.Join(dir, agentsFileName)
	section := strings.TrimRight(agentsTemplate, "\n")
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(p, []byte(section+"\n"), 0644); err != nil {
			return "", fmt.Errorf("failed to write %s: %w", p, err)
		}
		status("Created", sgrGreen, "%s", agentsFileName)
		return "created", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read %s: %w", p, err)
	}

	text := string(data)
	start := strings.Index(text, agentsStartMarker)
	end := strings.Index(text, agentsEndMarker)
	var updated, verb string
	switch {
	case start < 0 && end < 0:
		updated = strings.TrimRight(text, "\r\n")
		if updated != "" {
			updated += "\n\n"
		}
		updated += section + "\n"
		verb = "Added"
	case start >= 0 && end > start:
		end += len(agentsEndMarker)
		if text[start:end] == section {
			status("Up to date", sgrBlue, "%s %s", agentsFileName, dim("(ChainLink section)"))
			return "up_to_date", nil
		}
		updated = text[:start] + section + text[end:]
		verb = "Updated"
	default:
		warnf("%s has a broken ChainLink section (%s and %s are missing or out of order), so it was left alone",
			agentsFileName, agentsStartMarker, agentsEndMarker)
		return "left_alone", nil
	}
	if err := os.WriteFile(p, []byte(updated), 0644); err != nil {
		return "", fmt.Errorf("failed to write %s: %w", p, err)
	}
	status(verb, sgrGreen, "%s %s", agentsFileName, dim("(ChainLink section)"))
	return strings.ToLower(verb), nil
}

const (
	claudeFileName = "CLAUDE.md"
	// claudeImport is the line that makes Claude Code load AGENTS.md along
	// with the CLAUDE.md it is in.
	claudeImport = "@" + agentsFileName
)

// writeClaudeImport makes dir/CLAUDE.md import AGENTS.md, so Claude Code loads
// the ChainLink section. Claude Code reads AGENTS.md by itself only from
// v2.1.277, and only when there is no CLAUDE.md, .claude/CLAUDE.md or
// CLAUDE.local.md in the project or above it
// (https://code.claude.com/docs/en/memory#agents-md); an import works in every
// version and beside those files. A missing CLAUDE.md is created holding only
// the import. One that doesn't import AGENTS.md gets the import as its first
// line and is otherwise left as it is. One that imports it already, or is a
// link to AGENTS.md, is not touched.
func writeClaudeImport(dir string) (string, error) {
	p := filepath.Join(dir, claudeFileName)
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(p, []byte(claudeImport+"\n"), 0644); err != nil {
			return "", fmt.Errorf("failed to write %s: %w", p, err)
		}
		status("Created", sgrGreen, "%s %s", claudeFileName, dim("(imports "+agentsFileName+")"))
		return "created", nil
	}
	if err != nil {
		return "", fmt.Errorf("failed to read %s: %w", p, err)
	}
	upToDate := func() (string, error) {
		status("Up to date", sgrBlue, "%s %s", claudeFileName, dim("(imports "+agentsFileName+")"))
		return "up_to_date", nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		// Writing would change the file the link points to, which may be
		// AGENTS.md itself or a file outside the project.
		target, targetErr := os.Stat(p)
		agents, agentsErr := os.Stat(filepath.Join(dir, agentsFileName))
		if targetErr == nil && agentsErr == nil && os.SameFile(target, agents) {
			return upToDate()
		}
		warnf("%s is a link, so it was left alone; add a line with %s to the file it points to",
			claudeFileName, claudeImport)
		return "left_alone", nil
	}

	data, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("failed to read %s: %w", p, err)
	}
	// The import goes after a byte order mark, which has to stay first.
	text := string(data)
	body := strings.TrimPrefix(text, "\uFEFF")
	if importsAgents(body) {
		return upToDate()
	}
	updated := text[:len(text)-len(body)] + claudeImport
	if strings.TrimSpace(body) == "" {
		updated += "\n"
	} else {
		nl := "\n"
		if strings.Contains(body, "\r\n") {
			nl = "\r\n"
		}
		updated += nl + nl + body
	}
	if err := os.WriteFile(p, []byte(updated), info.Mode().Perm()); err != nil {
		return "", fmt.Errorf("failed to write %s: %w", p, err)
	}
	status("Added", sgrGreen, "%s %s", claudeFileName, dim("("+claudeImport+" import)"))
	return "added", nil
}

// importsAgents reports whether the CLAUDE.md text imports the AGENTS.md
// beside it: @AGENTS.md or @./AGENTS.md as a word of its own. Like Claude
// Code, it skips fenced code blocks and code spans, where the text is literal.
// When in doubt it answers no: a second import is harmless, a missing one
// means the section is never loaded.
func importsAgents(text string) bool {
	fence := "" // the marker that opened the code block we are in
	for line := range strings.Lines(text) {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if marker := fenceMarker(trimmed); marker != "" {
			fence = marker
			continue
		}
		for word := range strings.FieldsSeq(withoutCodeSpans(line)) {
			if word == claudeImport || word == "@./"+agentsFileName {
				return true
			}
		}
	}
	return false
}

// fenceMarker returns the run of three or more backticks or tildes that line
// starts with, which opens a fenced code block, or "". Backticks followed by
// more backticks later in the line are a code span, not a fence.
func fenceMarker(line string) string {
	for _, c := range []string{"`", "~"} {
		n := len(line) - len(strings.TrimLeft(line, c))
		if n >= 3 && !(c == "`" && strings.Contains(line[n:], "`")) {
			return line[:n]
		}
	}
	return ""
}

// withoutCodeSpans replaces each `code span` in line with a space. A span
// starts at a run of backticks and ends at the next run of the same length.
func withoutCodeSpans(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] != '`' {
			out.WriteByte(line[i])
			i++
			continue
		}
		n := 1
		for i+n < len(line) && line[i+n] == '`' {
			n++
		}
		end := closingBackticks(line, i+n, n)
		if end < 0 { // no closing run: the backticks are plain text
			out.WriteString(line[i : i+n])
			i += n
			continue
		}
		out.WriteByte(' ')
		i = end + n
	}
	return out.String()
}

// closingBackticks returns the index of the first run of exactly n backticks
// in line at or after from, or -1.
func closingBackticks(line string, from, n int) int {
	for i := from; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		run := 1
		for i+run < len(line) && line[i+run] == '`' {
			run++
		}
		if run == n {
			return i
		}
		i += run
	}
	return -1
}

func installSkills(o skillsOptions, target string) (skillsResult, error) {
	res := skillsResult{Target: target, Installed: []string{}, Replaced: []string{}, UpToDate: []string{}, Skipped: []string{}}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		return res, fmt.Errorf("%s is not a directory", target)
	}

	available, err := readSkills(bundledSkills)
	if err != nil {
		return res, fmt.Errorf("failed to read the bundled skills: %w", err)
	}
	if len(available) == 0 {
		return res, errors.New("this build of chainlink has no skills bundled")
	}

	names := slices.Sorted(maps.Keys(available))
	if len(o.Names) > 0 {
		var unknown []string
		for _, n := range o.Names {
			if available[n] == nil {
				unknown = append(unknown, n)
			}
		}
		if len(unknown) > 0 {
			return res, fmt.Errorf("unknown skill(s) %s; available: %s",
				strings.Join(unknown, ", "), strings.Join(names, ", "))
		}
		names = slices.Compact(slices.Sorted(slices.Values(o.Names)))
	}

	if err := os.MkdirAll(target, 0755); err != nil {
		return res, fmt.Errorf("failed to create %s: %w", target, err)
	}

	var installed, updated, current, skipped int
	for _, name := range names {
		files := available[name]
		dest := filepath.Join(target, name)
		_, statErr := os.Lstat(dest)
		exists := statErr == nil
		if exists {
			same, err := skillMatches(dest, files)
			if err != nil && !o.Force {
				// e.g. a symlink to a checkout that has since moved
				warnf("could not read the installed %s: %v", name, err)
			}
			if same {
				res.UpToDate = append(res.UpToDate, name)
				current++
				status("Up to date", sgrBlue, "%s", name)
				continue
			}
			if !o.Force {
				skipped++
				res.Skipped = append(res.Skipped, name)
				status("Skipped", sgrYellow, "%s %s", name, dim("(differs from this version)"))
				continue
			}
		}
		if err := writeSkill(dest, files); err != nil {
			return res, fmt.Errorf("failed to install %s: %w", name, err)
		}
		if exists {
			updated++
			res.Replaced = append(res.Replaced, name)
			status("Replaced", sgrGreen, "%s", name)
		} else {
			installed++
			res.Installed = append(res.Installed, name)
			status("Installed", sgrGreen, "%s", name)
		}
	}

	removed, kept, err := removeRetiredSkills(target, names, len(o.Names) == 0)
	if err != nil {
		return res, err
	}
	res.RetiredRemoved, res.RetiredKept = removed, kept

	removedWhat := "old ones removed"
	if removed == 1 {
		removedWhat = "old one removed"
	}
	summary := []string{}
	for _, c := range []struct {
		n    int
		what string
	}{{installed, "installed"}, {updated, "replaced"}, {current, "up to date"}, {skipped, "skipped"}, {removed, removedWhat}} {
		if c.n > 0 {
			summary = append(summary, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	status("Finished", sgrGreen, "%s %s", strings.Join(summary, ", "), dim("in "+target))
	if skipped > 0 {
		hintf("Skipped skills were changed locally or came from another chainlink version; re-run with --force to replace them.")
	}
	if kept > 0 {
		hintf("Kept skills are old-name copies that were edited or are links, so they were left in place; they load alongside the chnlk-* skills until you delete them.")
	}
	return res, nil
}

// retiredSkill is a skill an earlier release installed under a name this one
// no longer ships.
type retiredSkill struct {
	replacement string   // the bundled skill that took its place, or "" if dropped
	digests     []string // skillDigest of each version a release installed
}

// retiredSkills are the skills v0.2.5 and v0.2.6 installed before the suite
// was renamed to chnlk-* and cut down to general Roblox development.
// `chainlink skills` removes a copy identical to one of those versions, so it
// doesn't load beside its replacement, and leaves edited or linked copies alone.
var retiredSkills = map[string]retiredSkill{
	"chainlink": {"chnlk", []string{
		"03a2c7a80f5c7a44fd71857b04b7f9cf117353834f3d43ac9c34762d3b714fab", // v0.2.5
		"e667721b36251164af211e789c051494c0a289b08f0603ea9c907d5fc449f905", // v0.2.6
	}},
	"blink":               {"chnlk-blink", []string{"836ade07ee4f7bbef742c16c537e4e5ddab0ad203bf7345da471b79494eabf7b"}},
	"vide":                {"chnlk-vide", []string{"b993e11cf5bd96dfbb2811d3c1337d70bdb458f1bf11c2a916228b45d1b8fe01"}},
	"roblox-audio":        {"chnlk-audio", []string{"3791be3af6a3679d387be7ccbf474e16425a3a875836b9261d393978f1031987"}},
	"roblox-monetization": {"chnlk-market", []string{"d30bae0818cc69779cfa516231e1fcc88a3ffaee08792f7dad4c1e4e0176cab5"}},
	"roblox-performance":  {"chnlk-performance", []string{"186b17f97aa7f0965f9dabe5f363f5a8a03d78c7ddca302d2b6850ca508b5dfa"}},
	"roblox-security":     {"chnlk-security", []string{"71216aad47e0c9ac266f51e487a3be89bdf1278375d61b1f9ccc22cee578e8e8"}},
	"roblox-testing":      {"chnlk-testing", []string{"cbb5555b8a80325e303c002a6d151cf6af417f1c5e6c279e07a43f44c4b19cc0"}},
	"roblox-ui-design":    {"chnlk-ui-design", []string{"50322d0403e6a577fce2965099d91151e407f0bea5400814b86c69aaf9b41d9d"}},
	"chainlink-model":     {"chnlk-blender", []string{"4631acafb2ee794a5a6a31086f5267255c20957ceb33e044ef47b7a1f37389b1"}},
	"roblox-builder":      {"", []string{"2cf5b2da3588a746b0f3a86d1cdd685fcb085ee7010a876ef10ecd50009b124b"}},
	"roblox-combat":       {"", []string{"820d46dae1db624b0c72818be91e2636d13e57287b5389312299abd2048ea7b1"}},
	"roblox-game-design":  {"", []string{"588a30c6cabf74e98fbe0b3165f1f37275644e53af7fb504bf383cda1411de2d"}},
}

// removeRetiredSkills removes the retired skills in target that a release
// installed and nobody changed: all of them when all is set, otherwise only
// those replaced by one of names. It reports how many it removed and how many
// it left in place because they were edited or are links.
func removeRetiredSkills(target string, names []string, all bool) (removed, kept int, err error) {
	for _, old := range slices.Sorted(maps.Keys(retiredSkills)) {
		r := retiredSkills[old]
		if !all && (r.replacement == "" || !slices.Contains(names, r.replacement)) {
			continue
		}
		info, statErr := os.Lstat(filepath.Join(target, old))
		if statErr != nil {
			continue
		}
		why := "no longer bundled"
		if r.replacement != "" {
			why = "replaced by " + r.replacement
		}
		same := false
		if info.IsDir() { // not a symlink: Lstat
			files, readErr := readSkillDir(os.DirFS(target), old)
			same = readErr == nil && slices.Contains(r.digests, skillDigest(files))
		}
		if !same {
			kept++
			status("Kept", sgrYellow, "%s %s", old, dim("("+why+", but edited or linked)"))
			continue
		}
		if err := os.RemoveAll(filepath.Join(target, old)); err != nil {
			return removed, kept, fmt.Errorf("failed to remove %s: %w", old, err)
		}
		removed++
		status("Removed", sgrGreen, "%s %s", old, dim("("+why+")"))
	}
	return removed, kept, nil
}
