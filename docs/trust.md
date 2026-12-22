# Trust

ChainLink downloads programs and runs them: the tools in `chain.toml`, Lune, and its own updates. It also downloads packages, which become code in your game. This page says what ChainLink trusts when it does that, what it checks, and what it does not.

In short: once a version of something has been installed and pinned in `chain.lock`, nobody can swap the file behind that version without ChainLink refusing it. The first download of a version is trusted, and so is whoever wrote it.

## What is trusted

- **GitHub.** Tools, Lune and ChainLink's own releases come from GitHub release assets over HTTPS. The digest GitHub's API reports for an asset comes from GitHub too.
- **The package registry.** Packages come from `api.wally.run` over HTTPS. The registry publishes no checksums.
- **The first download of a version.** Nothing says what a file should be the first time anyone on the project installs it. ChainLink records what arrived and holds every later download to it (trust on first use).
- **Tool and package authors.** A tool is a program that runs with your permissions, and ChainLink does not sandbox it. A package is code that runs in your game.
- **`chain.toml` and `chain.lock`.** Whoever can change them chooses what gets installed and what hash it must have. Review a change to `chain.lock` like a change to code: a new hash for a version that did not change means the file behind that version was replaced.
- **Your home folder.** `~/.chainlink` holds the installed tools and packages and a record of the file each was installed from. `~/.chainlink/auth.toml` holds your registry tokens and your Roblox Open Cloud key in plain text (on macOS and Linux the file is readable only by your user). Anyone who can write to `~/.chainlink` can replace a tool, and anyone who can read `auth.toml` can publish as you.
- **ChainLink's release build.** Release binaries are built by the GitHub Actions workflow in this repository. You trust that workflow, its runner and the Go toolchain.

A `GITHUB_TOKEN` in your environment is sent to GitHub's API only, never with a download.

## What the lock file does

`chainlink install` writes `chain.lock` beside `chain.toml`. For each package it records the SHA-256 of the zip, and for each tool the release tag, the asset's name and its SHA-256, once per platform that has installed it.

After that:

- Every download of a pinned item is hashed before it is unpacked. If the hash differs, nothing is installed and the error names both hashes. This holds for `install`, for the tool proxy's automatic install and for `check`.
- A pinned tool is taken from the release by the asset name in the lock, so a new asset added to a release is not picked up instead.
- `install` checks that each copy already in `~/.chainlink` was installed from the pinned file. A copy with no record of where it came from (installed by an older ChainLink) is downloaded again once and checked.
- A tool whose cached copy is known to come from a different file than the lock pins is not run until `chainlink install` has fetched the pinned one.
- Where GitHub reports a digest for an asset, the download is checked against that as well, pinned or not.

This defends against a release asset or package that is replaced after you pinned it: a re-uploaded asset, a tag moved to another release, an account or registry compromised later, or a teammate or CI machine being served different bytes than you were.

It does not defend against:

- **A bad first download.** If the release was already malicious, or was tampered with, when the first person installed it, the lock pins the bad file. The same holds for each platform's first install, since each platform pins its own asset.
- **A bad version chosen on purpose.** The lock says a file did not change. It does not say the file is safe.
- **A change to `chain.lock` itself.** `chainlink install --repin` and anyone with commit access can replace a pin. That is what review is for.
- **Changes on disk after install.** Installed copies in `~/.chainlink` are not hashed again when they are used.
- **What a tool does when it runs**, including anything it downloads itself.

## What the release checksums do

Each ChainLink release publishes a `SHA256SUMS` file next to its binaries and a build provenance attestation for them. `chainlink update` checks the binary it downloaded against `SHA256SUMS`, and against the digest GitHub reports, before installing it, and refuses on a mismatch.

This catches a corrupted download and a binary swapped without the sums file being swapped too. It does not catch someone who can replace both files in the release, because both come from the same place. The attestation does cover that, since it is signed for the workflow run that built the binaries, but `chainlink update` does not check it. You can:

```bash
gh attestation verify chainlink-darwin-arm64 -R Sawblade-Entertainment/tool-chainlink
sha256sum -c SHA256SUMS --ignore-missing    # macOS: shasum -a 256 -c SHA256SUMS --ignore-missing
```

A release build of ChainLink also carries the SHA-256 of each asset of the Lune release it installs, taken from GitHub when ChainLink was built. `self-install` and `update` refuse a Lune download that differs, so replacing a Lune asset later does not reach you. Lune is still trusted as it was on the day of the build.

## Known gaps

- The first install of a version, on each platform, is not verified against anything but GitHub's own digest. Packages have not even that.
- Releases up to v0.2.15 have no `SHA256SUMS`. `chainlink update` installs such a release with a warning, checked against GitHub's digest only.
- Your first copy of ChainLink is a file you download yourself. Check it with the commands above if you want to.
- `chainlink update` does not verify the attestation, and ChainLink verifies no signatures that tool authors publish.
- A tool cached by an older ChainLink runs unchecked until you run `chainlink install` in a project that lists it.
- `serve` and `build` read packages from `~/.chainlink` without checking them again.
- A ChainLink built from source has no Lune hashes built in and checks Lune against GitHub's digest only.
- `auth.toml` is plain text. Prefer `ROBLOX_API_KEY` from a secret store in CI. `chainlink whoami` says what is saved and whose the Open Cloud key is without printing any of it, so nothing has to open the file to find out. To learn whose the key is it sends the key to Roblox (`apis.roblox.com/api-keys/v1/introspect`), the service that issued it; `--offline` sends nothing.
- `chainlink audio search` and `chainlink audio check` ask Roblox's Creator Store without a key. `audio check` sends the Open Cloud key, to Open Cloud only, for the IDs the Creator Store does not know.
