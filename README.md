# ChainLink

ChainLink is a tool manager for Roblox development, allowing you to easily manage tools and packages for your project.

## Installation

### From Releases
Download the binary for your platform from the [Releases](https://github.com/Sawblade-Entertainment/tool-chainlink/releases) page.

### From Source
```bash
make        # runs tests, then builds all platforms into bin/
```

## Usage

ChainLink uses a `chain.toml` file in your project root to track dependencies.

### Basic Commands

```bash
# Initialize a new ChainLink project
# Creates chain.toml and empty client/ and server/ folders
chainlink init

# Install all tools and packages defined in chain.toml
# (asks before downloading anything new; -y skips the prompt)
chainlink install
chainlink install -y

# install writes chain.lock, the SHA-256 of every download: commit it.
# A later download that differs is refused. If a file was replaced upstream
# on purpose, this downloads everything again and pins what it gets:
chainlink install --repin

# Add a tool to your project
# Format: owner/repo@tag (e.g., BurntSushi/toml@v1.6.0)
chainlink add owner/repo@tag --tool

# Add a package to your project
# Format: scope/name@version (e.g., my-scope/my-package@1.0.0)
chainlink add scope/name@version --package

# Remove a tool or package
chainlink remove name

# Start the ChainLink server (-p <port> to use another port than chainlink.json's)
chainlink serve

# Type-check and lint the project without Studio (exit 1 on errors)
chainlink check

# Check that Studio has applied every synced change (--wait: wait until it has)
chainlink status --wait

# Print a script as Studio gets it (header, macro helpers, mod wrapper),
# or map a line number from a Studio error to the file's line
chainlink expand server/DataService.luau
chainlink expand server/DataService.luau --line 12

# Open a dashboard of your setup and this project in the browser
chainlink ui

# Install ChainLink globally to your system
chainlink self-install

# Install the Claude Code skills bundled with ChainLink to ~/.claude/skills
# (--project: ./.claude/skills plus a ChainLink section in ./AGENTS.md,
#  which ./CLAUDE.md is made to import; --path <dir>: another directory;
#  --force: replace changed skills)
chainlink skills
chainlink skills --project

# Authenticate with a registry to publish packages
chainlink login

# Publish the current project as a package to a registry
chainlink publish

# Save a Roblox Open Cloud API key (used by assets and publish-place)
chainlink login-cloud

# Show which credentials are saved and whose the Open Cloud key is,
# without printing them (--offline: don't ask Roblox)
chainlink whoami

# Upload new or changed files in assets/ to Roblox (see [Roblox] below)
chainlink assets

# Publish a place file to Roblox, or build this project and publish it
chainlink publish-place [game.rbxl]

# Find sounds any experience may play, in the catalogs Roblox licenses
# (--type sfx|music, --min-seconds, --max-seconds, --limit; --all: the whole Creator Store)
chainlink audio search coin pickup --type sfx

# Check that every sound ID in the project's Luau and every uploaded audio file loads
# (or pass IDs or files; exit 1 if one would not)
chainlink audio check

# Show help (for every command and flag as JSON: chainlink help --json)
chainlink help
```

### Using ChainLink from scripts and agents

Every command takes `--json` (and `-h` for its usage), built to be driven by an AI agent or a script:

- **Machine-readable.** With `--json`, a command prints its result as one line of JSON on stdout. Status lines, hints and warnings go to stderr. Field names are stable: fields are added, never renamed or removed.
- **Discoverable.** `chainlink help --json` describes every command, flag, default and exit code in one call; `chainlink <command> -h --json` describes one.
- **Never prompts with `--json`.** What is missing is a usage error that names the flag to pass, such as `install` without `-y` (use `install --dry-run --json` to see what it would download first).
- **Actionable errors.** With `--json`, an error goes to stderr as `{"error": "...", "usage": "...", "code": "..."}`; a usage error carries the command's usage line. `code` names the kind of failure (`serve-not-running`, `not-a-project`, `cloud-key-rejected`, ...), so branch on it instead of matching the message. Codes are never renamed; `chainlink help --json` lists them with what to do about each, as does [docs/usage/errors.md](docs/usage/errors.md). A failed `check` or `audio check`, an out-of-sync `status` and a `whoami` with nothing usable carry a `code` in their result (`status` tells "no plugin connected" from "place locked by another user" this way).
- **Stable exit codes.** 0 success, 1 failure, 2 bad usage. A failed `check` or `audio check`, an out-of-sync `status` and a `whoami` with nothing usable exit 1 with their result on stdout.
- **Forgiving flags.** Flags go before or after arguments, with one dash or two; `--` ends them.

```bash
chainlink help --json                  # every command and flag
chainlink install --dry-run --json     # what would be downloaded
chainlink add Owner/Repo@v1.0.0 --tool --json
chainlink check --json client          # {"files":..,"errors":..,"diagnostics":[..]}
chainlink serve --json &               # prints {"url","port","session"} once listening
```

## Configuration

The `chain.toml` file is structured as follows:

```toml
[Package]
  Name = "MyProject"
  Version = "1.0.0"
  License = "MIT"
  Description = "A great project"
  Website = "https://example.com"

[Tools]
  selene = "Kampfkarren/selene@0.32.0"

[Packages]
  razorinput = "vibeonline/razorinput@0.1.4"

[Roblox]
  PlaceId = 1234567890   # place that publish-place uploads to
  UserId = 12345         # owner of uploaded assets (or GroupId = ...)
```

`chainlink assets` and `chainlink publish-place` use a Roblox Open Cloud API key, saved with `chainlink login-cloud`. The `ROBLOX_API_KEY` environment variable or an `--api-key` flag overrides it. `chainlink whoami` says whether a key is saved, where it comes from and which Roblox user it acts as, and never prints it.

### Lock file

`chainlink install` writes `chain.lock` next to `chain.toml`: the SHA-256 of the file each tool (per platform) and package was installed from. Commit it. From then on every download of a pinned version, on any machine, is checked against it before it is unpacked, and a mismatch fails with both hashes and installs nothing. The first download of a version is trusted. `chainlink install --dry-run --json` says whether each item is pinned, and `chainlink install --repin` pins again when a file was replaced upstream on purpose. `chainlink update` checks its download against the release's `SHA256SUMS`. [docs/trust.md](docs/trust.md) says what all of this does and does not defend against.

## Tool Proxying

ChainLink can act as a proxy for the tools it manages. If you create a symlink to the `chainlink` binary named after a tool in your `chain.toml` (e.g., `selene` -> `chainlink`), running that symlink will automatically execute the corresponding tool with the correct version.
