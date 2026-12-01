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
# Creates chain.toml and a basic project structure (client/, server/, shared/, prefab/, assets/)
chainlink init

# Install all tools and packages defined in chain.toml
# (asks before downloading anything new; -y skips the prompt)
chainlink install
chainlink install -y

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

# Open a dashboard of your setup and this project in the browser
chainlink ui

# Install ChainLink globally to your system
chainlink self-install

# Install the Claude Code skills bundled with ChainLink to ~/.claude/skills
# (--project: ./.claude/skills plus a ChainLink section in ./AGENTS.md,
#  --path <dir>: another directory, --force: replace changed skills)
chainlink skills
chainlink skills --project

# Authenticate with a registry to publish packages
chainlink login

# Publish the current project as a package to a registry
chainlink publish

# Save a Roblox Open Cloud API key (used by assets and publish-place)
chainlink login-cloud

# Upload new or changed files in assets/ to Roblox (see [Roblox] below)
chainlink assets

# Publish a place file to Roblox, or build this project and publish it
chainlink publish-place [game.rbxl]

# Show help
chainlink help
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

`chainlink assets` and `chainlink publish-place` use a Roblox Open Cloud API key, saved with `chainlink login-cloud`. The `ROBLOX_API_KEY` environment variable or an `--api-key` flag overrides it.

## Tool Proxying

ChainLink can act as a proxy for the tools it manages. If you create a symlink to the `chainlink` binary named after a tool in your `chain.toml` (e.g., `selene` -> `chainlink`), running that symlink will automatically execute the corresponding tool with the correct version.
