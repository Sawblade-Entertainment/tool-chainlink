package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// stubBundledLune replaces the Lune download with a counter.
func stubBundledLune(t *testing.T) *int {
	t.Helper()
	calls := 0
	old := installBundledLune
	installBundledLune = func() error { calls++; return nil }
	t.Cleanup(func() { installBundledLune = old })
	return &calls
}

func setBundledLuneVersion(t *testing.T, v string) {
	t.Helper()
	old := bundledLuneVersion
	bundledLuneVersion = v
	t.Cleanup(func() { bundledLuneVersion = old })
}

func TestBundledLuneSpec(t *testing.T) {
	for _, v := range []string{"0.11.2", "v0.11.2", " 0.11.2\n"} {
		setBundledLuneVersion(t, v)
		if got := bundledLuneSpec(); got != "lune-org/lune@0.11.2" {
			t.Errorf("bundledLuneSpec(%q) = %q", v, got)
		}
	}
}

func TestInstallBundledLuneFromGitHub(t *testing.T) {
	home, _ := installTestHome(t)
	setBundledLuneVersion(t, "0.11.2")
	g := installNewFakeGitHub(t, "lune-org/lune")
	asset := installHostAsset("lune-0.11.2", "")
	if runtime.GOOS == "windows" {
		asset += ".exe"
	}
	// Lune tags its releases with a 'v'.
	g.tags["v0.11.2"] = []string{asset}
	g.files[asset] = installELF

	if err := installBundledLune(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".chainlink", "tools", "lune", "0.11.2")
	if found, err := findToolBinary(dir, "lune", runtime.GOOS); err != nil {
		t.Fatalf("lune not installed in %s: %v", dir, err)
	} else if got := installReadFile(t, found); got != string(installELF) {
		t.Errorf("lune binary = %q", got)
	}
	if runtime.GOOS != "windows" {
		if _, err := os.Lstat(filepath.Join(home, ".chainlink", "bin", "lune")); err != nil {
			t.Errorf("no lune link in ~/.chainlink/bin: %v", err)
		}
	}

	// A second run (update when already current) downloads nothing.
	before := g.downloads.Load()
	if err := installBundledLune(); err != nil {
		t.Fatal(err)
	}
	if n := g.downloads.Load() - before; n != 0 {
		t.Errorf("reinstall downloaded %d files", n)
	}
}

func TestHandleUpdateAlreadyLatestInstallsLune(t *testing.T) {
	updateTestSetup(t, "v0.3.0", "v0.3.0")
	calls := stubBundledLune(t)
	if err := handleUpdate(nil); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Errorf("Lune installs = %d, want 1", *calls)
	}
	// --check only reports.
	if err := handleUpdate([]string{"--check"}); err != nil {
		t.Fatal(err)
	}
	if *calls != 1 {
		t.Errorf("--check installed Lune")
	}
}

func TestProxyFallsBackToBundledLune(t *testing.T) {
	home, _ := installTestHome(t)
	setBundledLuneVersion(t, "0.11.2")
	t.Chdir(t.TempDir()) // no chain.toml
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the tool")
	}
	dir := filepath.Join(home, ".chainlink", "tools", "lune", "0.11.2")
	out := filepath.Join(t.TempDir(), "ran")
	installWriteFile(t, filepath.Join(dir, "lune"), []byte("#!/bin/sh\necho \"$@\" > "+out+"\n"), 0755)

	if err := proxyToToolOrBundled("lune", []string{"run", "x"}); err != nil {
		t.Fatal(err)
	}
	if got := installReadFile(t, out); got != "run x\n" {
		t.Errorf("lune ran with %q", got)
	}

	// Other tools still need chain.toml.
	if err := proxyToToolOrBundled("selene", nil); err == nil {
		t.Error("selene ran without chain.toml")
	}
}
