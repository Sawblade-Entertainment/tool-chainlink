# Installation

ChainLink can be installed either from pre-built releases or by building from source.

## From Releases

1. Navigate to the [Releases](https://github.com/Sawblade-Entertainment/tool-chainlink/releases) page.
2. Download the binary corresponding to your operating system and architecture (e.g., `chainlink-darwin-arm64` for Apple Silicon Macs).
3. Run the binary directly from your downloads folder. As long as the binary name retains its release prefix (e.g., `chainlink-darwin-arm64`), it will automatically trigger a global installation.

```bash
# Example for macOS arm64
./chainlink-darwin-arm64
```

This will install the binary to `~/.chainlink/bin/chainlink` and attempt to update your system `PATH`.

On Windows you can double-click `chainlink-windows-amd64.exe` (or the arm64 one). If SmartScreen says "Windows protected your PC", click **More info**, then **Run anyway**. It installs to `%USERPROFILE%\.chainlink\bin\chainlink.exe`, adds that folder to your user `PATH`, and keeps its window open until you press Enter. Open a new terminal afterwards to use `chainlink`.

## From Source

If you have Go installed on your system, you can build ChainLink directly from the repository:

```bash
git clone https://github.com/Sawblade-Entertainment/tool-chainlink.git
cd tool-chainlink
make        # runs tests, then builds all platforms into bin/
```

## Global Installation

Once you have the `chainlink` binary, you can use the built-in `self-install` command to set up the tool permanently on your system:

```bash
./chainlink self-install
```

This command will:
1. Create a directory at `~/.chainlink/bin`.
2. Copy the current binary to that directory.
3. Add `~/.chainlink/bin` to your `PATH`: in your shell configuration file (e.g., `.zshrc` or `.bashrc`) on macOS and Linux, and in your user `PATH` on Windows.
4. Install the ChainLink plugin into Roblox Studio's plugins folder.
5. Download [Lune](https://github.com/lune-org/lune) from GitHub into `~/.chainlink/tools/lune` and link `~/.chainlink/bin/lune` (`lune.exe` on Windows). You get the Lune release that was latest when your ChainLink release was built. A project whose `chain.toml` pins its own `lune` under `[Tools]` still uses that one; anywhere else, `lune` runs this one.

After running this, restart your terminal or run `source ~/.zshrc` (or the equivalent for your shell) to start using `chainlink` from anywhere.

## Updating

ChainLink checks GitHub for a newer release at most once a day and, when one is out, prints a notice after the command you ran. To update:

```bash
chainlink update
```

This downloads the latest release for your platform into `~/.chainlink/bin`, checks it against the release's `SHA256SUMS` file before installing it (see [Trust](../trust.md); a release from before that file was published installs with a warning), refreshes the Studio plugin, and downloads the Lune release that ChainLink release was built with (already up to date, it still downloads Lune if it's missing). Use `chainlink update --check` to only see whether an update is available, and `chainlink version` to see what you're running.

The check is skipped in CI, when output isn't a terminal, and for builds made from source. Set `CHAINLINK_NO_UPDATE_CHECK=1` to turn it off.

### Windows: updating from v0.2.11 or older

On Windows, `chainlink update` in v0.2.3 through v0.2.11 rejects every release with `downloaded chainlink-windows-….exe is not an executable`. Updating from those versions can't work, so reinstall once by hand: download `chainlink-windows-amd64.exe` (or `chainlink-windows-arm64.exe`) from the [latest release](https://github.com/Sawblade-Entertainment/tool-chainlink/releases/latest) and double-click it. It replaces `%USERPROFILE%\.chainlink\bin\chainlink.exe` and refreshes the Studio plugin and your `PATH`. Or, in PowerShell (use `arm64` in both names on an ARM PC):

```powershell
irm https://github.com/Sawblade-Entertainment/tool-chainlink/releases/latest/download/chainlink-windows-amd64.exe -OutFile "$env:TEMP\chainlink-windows-amd64.exe"; & "$env:TEMP\chainlink-windows-amd64.exe"
```

From v0.2.12 on, `chainlink update` works on Windows. The first v0.2.12 build still had the old check, so if you installed v0.2.12 before December 13, 2026, reinstall the same way once.
