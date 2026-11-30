package main

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

var testSkillFiles = map[string]string{
	"chainlink/SKILL.md":           "---\nname: chainlink\n---\nv1",
	"vide/SKILL.md":                "---\nname: vide\n---\nv1",
	"vide/references/api.md":       "api v1",
	"vide/.DS_Store":               "finder junk",
	"roblox-builder/SKILL.md":      "builder",
	"roblox-builder/build.py":      "print('hi')",
	"roblox-builder/__init__.py":   "",
	"not-a-skill/notes.md":         "no SKILL.md here",
	".hidden/SKILL.md":             "hidden",
	"README.md":                    "not a skill folder",
	"chainlink/scripts/run_me.lua": "print(1)",
}

// useSkills makes installSkills read files (paths under the skills root).
func useSkills(t *testing.T, files map[string]string) {
	t.Helper()
	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(body), Mode: 0644}
	}
	old := bundledSkills
	bundledSkills = fsys
	t.Cleanup(func() { bundledSkills = old })
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestBundledSkills(t *testing.T) {
	skills, err := readSkills(bundledSkills)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"chainlink", "chainlink-model", "blink", "vide", "roblox-ui-design"} {
		if skills[want] == nil {
			t.Errorf("bundled skills are missing %s (have %v)", want, slices.Sorted(maps.Keys(skills)))
		}
	}
	for name, files := range skills {
		if !strings.Contains(string(files["SKILL.md"]), "name: "+name) {
			t.Errorf("%s/SKILL.md does not declare name: %s", name, name)
		}
		for rel := range files {
			if skillIgnored(rel) {
				t.Errorf("%s/%s should not be bundled", name, rel)
			}
		}
	}
	if skills["chainlink-model"]["scripts/clmodel.py"] == nil {
		t.Error("nested skill files should be bundled")
	}
}

func TestParseSkillsArgs(t *testing.T) {
	o, err := parseSkillsArgs([]string{"vide", "--project", "chainlink", "-force"})
	if err != nil {
		t.Fatal(err)
	}
	if !o.Project || !o.Force || o.Path != "" || !slices.Equal(o.Names, []string{"vide", "chainlink"}) {
		t.Errorf("got %+v", o)
	}

	o, err = parseSkillsArgs([]string{"-path", "/x/skills"})
	if err != nil || o.Path != "/x/skills" || len(o.Names) != 0 {
		t.Errorf("got %+v, %v", o, err)
	}

	if _, err := parseSkillsArgs([]string{"-project", "-path", "x"}); err == nil {
		t.Error("expected an error for --project with --path")
	}
	if _, err := parseSkillsArgs([]string{"--bogus"}); err == nil {
		t.Error("expected an error for an unknown flag")
	}
}

func TestSkillsTarget(t *testing.T) {
	home := filepath.FromSlash("/home/u")
	cwd := filepath.FromSlash("/work/game")
	if runtime.GOOS == "windows" {
		home, cwd = `C:\Users\u`, `C:\work\game`
	}
	tests := []struct {
		o    skillsOptions
		want string
	}{
		{skillsOptions{}, filepath.Join(home, ".claude", "skills")},
		{skillsOptions{Project: true}, filepath.Join(cwd, ".claude", "skills")},
		{skillsOptions{Path: "agent-skills"}, filepath.Join(cwd, "agent-skills")},
		{skillsOptions{Path: "~/my-skills"}, filepath.Join(home, "my-skills")},
		{skillsOptions{Path: "../other/.claude"}, filepath.Join(cwd, "..", "other", ".claude", "skills")},
		{skillsOptions{Path: "~/.claude/"}, filepath.Join(home, ".claude", "skills")},
	}
	for _, tt := range tests {
		if got := skillsTarget(tt.o, home, cwd); got != tt.want {
			t.Errorf("skillsTarget(%+v) = %q, want %q", tt.o, got, tt.want)
		}
	}
}

func TestReadSkills(t *testing.T) {
	useSkills(t, testSkillFiles)
	skills, err := readSkills(bundledSkills)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(skills)), []string{"chainlink", "roblox-builder", "vide"}; !slices.Equal(got, want) {
		t.Errorf("skills = %v, want %v", got, want)
	}
	if string(skills["vide"]["references/api.md"]) != "api v1" {
		t.Error("nested skill files should be included")
	}
	if _, ok := skills["vide"][".DS_Store"]; ok {
		t.Error(".DS_Store should be left out")
	}
	if _, ok := skills["roblox-builder"]["__init__.py"]; !ok {
		t.Error("empty and underscore-prefixed files should be included")
	}
}

func TestInstallSkillsFreshAndRerun(t *testing.T) {
	useSkills(t, testSkillFiles)
	target := filepath.Join(t.TempDir(), "skills")

	if err := installSkills(skillsOptions{}, target); err != nil {
		t.Fatal(err)
	}
	if got, want := dirNames(t, target), []string{"chainlink", "roblox-builder", "vide"}; !slices.Equal(got, want) {
		t.Fatalf("installed %v, want %v (no temp folders left behind)", got, want)
	}
	vide := readTree(t, filepath.Join(target, "vide"))
	want := map[string]string{"SKILL.md": testSkillFiles["vide/SKILL.md"], "references/api.md": "api v1"}
	if !maps.Equal(vide, want) {
		t.Errorf("vide = %v, want %v", vide, want)
	}

	// Running again with identical content changes nothing, and Finder
	// metadata doesn't count as a local change.
	os.WriteFile(filepath.Join(target, "vide", ".DS_Store"), []byte("x"), 0644)
	skills, _ := readSkills(bundledSkills)
	if same, err := skillMatches(filepath.Join(target, "vide"), skills["vide"]); err != nil || !same {
		t.Errorf("skillMatches with .DS_Store = %v, %v; want true", same, err)
	}
	if err := installSkills(skillsOptions{}, target); err != nil {
		t.Fatal(err)
	}
}

func TestInstallSkillsSkipsChangedUnlessForced(t *testing.T) {
	useSkills(t, testSkillFiles)
	target := t.TempDir()
	if err := installSkills(skillsOptions{}, target); err != nil {
		t.Fatal(err)
	}

	// A local edit and an extra file are both kept without --force.
	edited := filepath.Join(target, "chainlink", "SKILL.md")
	os.WriteFile(edited, []byte("my edits"), 0644)
	extra := filepath.Join(target, "vide", "mine.md")
	os.WriteFile(extra, []byte("mine"), 0644)

	// A newer chainlink also changes roblox-builder, which is untouched locally.
	updated := maps.Clone(testSkillFiles)
	updated["roblox-builder/SKILL.md"] = "builder v2"
	useSkills(t, updated)

	if err := installSkills(skillsOptions{}, target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(edited); string(data) != "my edits" {
		t.Errorf("local edit was overwritten: %q", data)
	}
	if _, err := os.Stat(extra); err != nil {
		t.Errorf("extra file was removed: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(target, "roblox-builder", "SKILL.md")); string(data) != "builder" {
		t.Errorf("an existing skill was replaced without --force: %q", data)
	}

	if err := installSkills(skillsOptions{Force: true}, target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(edited); string(data) != testSkillFiles["chainlink/SKILL.md"] {
		t.Errorf("--force did not replace the edited skill: %q", data)
	}
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Errorf("--force should replace the whole folder, extra file stat = %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(target, "roblox-builder", "SKILL.md")); string(data) != "builder v2" {
		t.Errorf("--force did not update roblox-builder: %q", data)
	}
	for _, name := range dirNames(t, target) {
		if strings.HasPrefix(name, ".") {
			t.Errorf("left behind %s", name)
		}
	}
}

func TestInstallSkillsNamed(t *testing.T) {
	useSkills(t, testSkillFiles)
	target := t.TempDir()

	if err := installSkills(skillsOptions{Names: []string{"vide", "vide"}}, target); err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, target); !slices.Equal(got, []string{"vide"}) {
		t.Errorf("installed %v, want only vide", got)
	}

	err := installSkills(skillsOptions{Names: []string{"vide", "nope", "not-a-skill"}}, target)
	if err == nil || !strings.Contains(err.Error(), "nope, not-a-skill") || !strings.Contains(err.Error(), "available: chainlink, roblox-builder, vide") {
		t.Errorf("err = %v", err)
	}
}

func TestInstallSkillsForceReplacesSymlinkNotItsTarget(t *testing.T) {
	useSkills(t, testSkillFiles)
	target := t.TempDir()

	// A skill installed with the suite's `install.sh --link`, pointing into a checkout.
	checkout := filepath.Join(t.TempDir(), "vide")
	os.MkdirAll(checkout, 0755)
	os.WriteFile(filepath.Join(checkout, "SKILL.md"), []byte("work in progress"), 0644)
	if err := os.Symlink(checkout, filepath.Join(target, "vide")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	if err := installSkills(skillsOptions{Force: true, Names: []string{"vide"}}, target); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(target, "vide"))
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Fatalf("vide should now be a real folder: %v, %v", info, err)
	}
	if data, _ := os.ReadFile(filepath.Join(checkout, "SKILL.md")); string(data) != "work in progress" {
		t.Errorf("the linked checkout was modified: %q", data)
	}
}

func TestInstallSkillsErrors(t *testing.T) {
	useSkills(t, map[string]string{"README.md": "x"})
	if err := installSkills(skillsOptions{}, t.TempDir()); err == nil || !strings.Contains(err.Error(), "no skills") {
		t.Errorf("no skills: err = %v", err)
	}

	useSkills(t, testSkillFiles)
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0644)
	if err := installSkills(skillsOptions{}, file); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("file target: err = %v", err)
	}
}

// skillsInProject runs `chainlink skills args...` from a fresh project folder
// with a fake home, and returns the project folder.
func skillsInProject(t *testing.T, args ...string) string {
	t.Helper()
	useSkills(t, testSkillFiles)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	dir := t.TempDir()
	t.Chdir(dir)
	if err := handleSkills(args); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAgentsTemplateHasMarkers(t *testing.T) {
	section := strings.TrimRight(agentsTemplate, "\n")
	if !strings.HasPrefix(section, agentsStartMarker) || !strings.HasSuffix(section, agentsEndMarker) ||
		strings.Count(section, agentsStartMarker) != 1 || strings.Count(section, agentsEndMarker) != 1 {
		t.Fatalf("templates/AGENTS.md must start with %s and end with %s", agentsStartMarker, agentsEndMarker)
	}
}

func TestSkillsProjectWritesAgents(t *testing.T) {
	dir := skillsInProject(t, "--project")
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "chainlink", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, agentsFileName))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimRight(agentsTemplate, "\n") + "\n"
	if string(got) != want {
		t.Fatalf("AGENTS.md = %q, want the template", got)
	}

	// Running again leaves it as it is.
	if err := writeAgentsSection(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, agentsFileName)); string(again) != want {
		t.Fatalf("rerun changed AGENTS.md: %q", again)
	}
}

func TestSkillsWithoutProjectLeavesAgentsAlone(t *testing.T) {
	for _, args := range [][]string{nil, {"--path", "elsewhere"}} {
		dir := skillsInProject(t, args...)
		if _, err := os.Stat(filepath.Join(dir, agentsFileName)); !os.IsNotExist(err) {
			t.Errorf("skills %v wrote AGENTS.md (%v)", args, err)
		}
	}
}

func TestWriteAgentsSectionExistingFile(t *testing.T) {
	section := strings.TrimRight(agentsTemplate, "\n")
	old := agentsStartMarker + "\nold notes\n" + agentsEndMarker
	cases := []struct {
		name, before, after string
	}{
		{"appends to a file without the section", "# Agents\n\nBe nice.\n\n\n", "# Agents\n\nBe nice.\n\n" + section + "\n"},
		{"fills an empty file", "", section + "\n"},
		{"replaces only the old section", "# Agents\n\n" + old + "\n\n## Mine\nkeep\n", "# Agents\n\n" + section + "\n\n## Mine\nkeep\n"},
		{"leaves a section with no end marker", "# Agents\n" + agentsStartMarker + "\nhalf\n", "# Agents\n" + agentsStartMarker + "\nhalf\n"},
		{"leaves markers in the wrong order", agentsEndMarker + "\n" + agentsStartMarker + "\n", agentsEndMarker + "\n" + agentsStartMarker + "\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, agentsFileName)
			if err := os.WriteFile(p, []byte(c.before), 0644); err != nil {
				t.Fatal(err)
			}
			if err := writeAgentsSection(dir); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(p); string(got) != c.after {
				t.Errorf("AGENTS.md =\n%q\nwant\n%q", got, c.after)
			}
		})
	}
}

// TestChainlinkSkillListsEveryCommand keeps the bundled chainlink skill's CLI
// table in step with `chainlink help`, so agents learn about new commands.
func TestChainlinkSkillListsEveryCommand(t *testing.T) {
	data, err := fs.ReadFile(bundledSkillsFS, "skills/chainlink/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	skill := string(data)
	for _, c := range usageCommands {
		cmd := strings.Fields(c[0])[0]
		if cmd == "help" {
			continue
		}
		if !strings.Contains(skill, "| `chainlink "+cmd+"`") && !strings.Contains(skill, "| `chainlink "+cmd+" ") {
			t.Errorf("skills/chainlink/SKILL.md has no CLI table row for `chainlink %s`", cmd)
		}
	}
}
