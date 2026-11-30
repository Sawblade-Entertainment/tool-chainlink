package main

import (
	"bytes"
	"embed"
	"errors"
	"flag"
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
// one folder per skill, copied from
// github.com/Sawblade-Entertainment/skill-chainlink-suite. Shipping them in the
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
// skill names, so `chainlink skills vide --project` works as well.
func parseSkillsArgs(args []string) (skillsOptions, error) {
	var o skillsOptions
	fs := flag.NewFlagSet("skills", flag.ContinueOnError)
	fs.StringVar(&o.Path, "path", "", "install into this skills directory")
	fs.BoolVar(&o.Project, "project", false, "install into ./.claude/skills")
	fs.BoolVar(&o.Force, "force", false, "replace installed skills that differ from this version")
	for {
		if err := fs.Parse(args); err != nil {
			return o, err
		}
		if fs.NArg() == 0 {
			break
		}
		o.Names = append(o.Names, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if o.Project && o.Path != "" {
		return o, errors.New("use either --project or --path, not both")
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
		if err != nil {
			return nil, err
		}
		if _, ok := files["SKILL.md"]; ok {
			skills[name] = files
		}
	}
	return skills, nil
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
	if err := installSkills(o, skillsTarget(o, home, cwd)); err != nil {
		return err
	}
	if o.Project {
		return writeAgentsSection(cwd)
	}
	return nil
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
func writeAgentsSection(dir string) error {
	p := filepath.Join(dir, agentsFileName)
	section := strings.TrimRight(agentsTemplate, "\n")
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(p, []byte(section+"\n"), 0644); err != nil {
			return fmt.Errorf("failed to write %s: %w", p, err)
		}
		status("Created", sgrGreen, "%s", agentsFileName)
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", p, err)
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
			return nil
		}
		updated = text[:start] + section + text[end:]
		verb = "Updated"
	default:
		warnf("%s has a broken ChainLink section (%s and %s are missing or out of order), so it was left alone",
			agentsFileName, agentsStartMarker, agentsEndMarker)
		return nil
	}
	if err := os.WriteFile(p, []byte(updated), 0644); err != nil {
		return fmt.Errorf("failed to write %s: %w", p, err)
	}
	status(verb, sgrGreen, "%s %s", agentsFileName, dim("(ChainLink section)"))
	return nil
}

func installSkills(o skillsOptions, target string) error {
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		return fmt.Errorf("%s is not a directory", target)
	}

	available, err := readSkills(bundledSkills)
	if err != nil {
		return fmt.Errorf("failed to read the bundled skills: %w", err)
	}
	if len(available) == 0 {
		return errors.New("this build of chainlink has no skills bundled")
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
			return fmt.Errorf("unknown skill(s) %s; available: %s",
				strings.Join(unknown, ", "), strings.Join(names, ", "))
		}
		names = slices.Compact(slices.Sorted(slices.Values(o.Names)))
	}

	if err := os.MkdirAll(target, 0755); err != nil {
		return fmt.Errorf("failed to create %s: %w", target, err)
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
				current++
				status("Up to date", sgrBlue, "%s", name)
				continue
			}
			if !o.Force {
				skipped++
				status("Skipped", sgrYellow, "%s %s", name, dim("(differs from this version)"))
				continue
			}
		}
		if err := writeSkill(dest, files); err != nil {
			return fmt.Errorf("failed to install %s: %w", name, err)
		}
		if exists {
			updated++
			status("Replaced", sgrGreen, "%s", name)
		} else {
			installed++
			status("Installed", sgrGreen, "%s", name)
		}
	}

	summary := []string{}
	for _, c := range []struct {
		n    int
		what string
	}{{installed, "installed"}, {updated, "replaced"}, {current, "up to date"}, {skipped, "skipped"}} {
		if c.n > 0 {
			summary = append(summary, fmt.Sprintf("%d %s", c.n, c.what))
		}
	}
	status("Finished", sgrGreen, "%s %s", strings.Join(summary, ", "), dim("in "+target))
	if skipped > 0 {
		hintf("Skipped skills were changed locally or came from another chainlink version; re-run with --force to replace them.")
	}
	return nil
}
