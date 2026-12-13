package main

import (
	"strings"
)

// luneRepo is where Lune releases are published.
const luneRepo = "lune-org/lune"

// bundledLuneVersion is the Lune release that `chainlink self-install` and
// `chainlink update` download: the latest one when this binary was built.
// The Makefile sets it with -ldflags "-X main.bundledLuneVersion=0.11.2" from
// GitHub's latest Lune release; the value here is the fallback for builds
// that could not ask GitHub.
var bundledLuneVersion = "0.11.2"

// bundledLuneSpec is the tool spec for the bundled Lune, e.g.
// "lune-org/lune@0.11.2". The tag is written without 'v' so the install
// directory matches projects that pin "lune-org/lune@0.11.2".
func bundledLuneSpec() string {
	return luneRepo + "@" + strings.TrimPrefix(strings.TrimSpace(bundledLuneVersion), "v")
}

// installBundledLune downloads the bundled Lune into ~/.chainlink/tools and
// links ~/.chainlink/bin/lune to chainlink, which runs it outside projects
// whose chain.toml pins their own Lune. Already installed, it only checks
// the link. A package variable so tests can stub it.
var installBundledLune = func() error {
	_, err := InstallToolDir("lune", bundledLuneSpec())
	return err
}

// ensureBundledLune installs the bundled Lune, warning rather than failing:
// chainlink works without it.
func ensureBundledLune() {
	if err := installBundledLune(); err != nil {
		warnf("failed to install Lune (%s): %v (run `chainlink self-install` to retry)", bundledLuneSpec(), err)
	}
}
