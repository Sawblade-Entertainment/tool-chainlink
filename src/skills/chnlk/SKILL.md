---
name: chnlk
description: Build Roblox games with ChainLink (Sawblade Entertainment's tool/package manager, Studio sync server and Luau flavor). Use when editing a Roblox project with a chain.toml, writing Services/Controllers, using the `use`/`new`/`asset` macros, uploading assets or publishing places with Open Cloud, or running the `chainlink` CLI.
---

# ChainLink

Tool/package manager, Studio sync server, Open Cloud uploader and Luau flavor (bootstrapper + `use`/`new`/`asset` macros). Source: `Sawblade-Entertainment/tool-chainlink`. Early development: back up before risky changes. Use only the CLI flags and `chain.toml` keys listed here.

## CLI

| Command | Purpose |
|---|---|
| `chainlink init` | `git init` if needed; create `chain.toml` and empty `client/` and `server/` |
| `chainlink install [-y] [--dry-run]` | Install everything in `chain.toml`; asks before new downloads, `-y` skips (required without a terminal or with `--json`). `--dry-run` lists what would be downloaded |
| `chainlink add owner/repo@tag --tool` | Add a tool |
| `chainlink add scope/name@version --package` | Add a package |
| `chainlink remove <name>` | Remove a tool or package |
| `chainlink serve [-p <port>]` | Live-sync server for the Studio plugin (port 8013 or chainlink.json's; `-p` overrides). Only one Studio syncs a place at a time: others show "Locked by <user>" |
| `chainlink check [paths]` | Type-check (luau-lsp, strict, with `use`/`new` resolved so module types flow) and lint (selene, when the project has `selene.toml`) without Studio; skips generated scripts (Blink output); prints `file:line:col: severity[code]: message` with the file's own line numbers; exit 1 on errors |
| `chainlink status [--wait] [--timeout 30s]` | Whether the Studio plugin has applied every change `serve` has seen; exit 1 if not. `--wait` waits until it has |
| `chainlink ui [--port N] [--no-open]` | Browser dashboard of the setup and project, with buttons for the fixes |
| `chainlink build <out>` | Build a place (`.rbxl`/`.rbxlx`) or `src/` as a model (`.rbxm`/`.rbxmx`) |
| `chainlink sourcemap [-o path]` | Sourcemap for luau-lsp |
| `chainlink expand <file> [--line N]` | Print a script as `serve` and `build` send it to Studio (header, macro helpers, `mod` wrapper). `--line N` maps Studio line N to `file:line`, or names the injected line. `--json`: `source`, `offset`, `macros`, `wrapped`, `instance`, `line`. Exit 1 for a script that isn't synced |
| `chainlink login [--api URL --token T]` | Registry auth (GitHub device flow, or store a token) |
| `chainlink publish [--token T]` | Publish `src/` + `packages/` as a package (Wally-compatible, < 2 MB) |
| `chainlink login-cloud [--api-key K]` | Save a Roblox Open Cloud API key; prints the permissions it needs |
| `chainlink whoami [--offline]` | Whether an Open Cloud key is present, where from (`--api-key`, `ROBLOX_API_KEY`, saved), its name, owner, scopes and expiry, and which registries have a token. Never prints a key. Exit 1 if nothing is saved or Roblox refuses the key (`code` in the result) |
| `chainlink assets [--dry-run] [--api-key K]` | Upload new/changed files in `assets/` to Roblox |
| `chainlink audio search <words> [--type sfx\|music] [--min-seconds N] [--max-seconds N] [--limit N] [--all]` | Find sounds on the Creator Store, by default only in the catalogs Roblox licenses for any experience. No key needed. Prints `rbxassetid://` IDs with title, length and catalog |
| `chainlink audio check [ids or files]` | Check that sound IDs load: with no arguments every `rbxassetid://` in the synced Luau and every audio file in `assets.lock.json`. Exit 1 if one is `empty` (ID 0), `private`, `moderated`, `unverified` or `not-audio` (`chnlk-audio` §8) |
| `chainlink publish-place [--place ID] [--draft] [--api-key K] [file]` | Publish a `.rbxl`/`.rbxlx` (or, with no file, a build of this project) to `[Roblox] PlaceId` |
| `chainlink self-install` | Install to `~/.chainlink/bin`, add to PATH, install Studio plugin |
| `chainlink skills [names] [--project] [--path DIR] [--force]` | Install these skills to `~/.claude/skills` (`--project`: `./.claude/skills` plus a ChainLink section in `./AGENTS.md`, which `./CLAUDE.md` is made to import) |
| `chainlink update [--check] [--force]` | Update chainlink from GitHub releases (also refreshes the Studio plugin) |
| `chainlink version` | Print the version |
| `chainlink help [command]` | Usage; `chainlink help --json` describes every command, flag, default and exit code |

- **Agent use:** every command takes `--json` (one dash or two). It then prints its result as one line of JSON on stdout, moves status lines to stderr, never prompts, and reports an error to stderr as `{"error": "...", "usage": "...", "code": "..."}`. Branch on `code` (`serve-not-running`, `not-a-project`, `confirmation-required`, ...), not on the message: codes are never renamed, `chainlink help --json` lists each under `error_codes` with what to do about it, and an error without one has no `code` field. The result of a failed `check` (`check-failed`) or `audio check` (`audio-check-failed`), an out-of-sync `status` (`plugin-not-connected`, `place-locked`, `sync-failed`, `sync-pending`) or a `whoami` with nothing usable (`cloud-key-missing`, `cloud-key-rejected`) carries a `code` too. Exit codes: 0 success, 1 failure (those four also exit 1, with the result on stdout), 2 bad usage. `chainlink help --json` lists every command and flag in one call; `chainlink <command> -h --json` describes one. Field names are stable: new fields are added, none renamed. Flags may come before or after arguments.
- With `--json`, `install` without `-y` fails (exit 2) instead of asking; `install --dry-run --json` first lists what it would download. `login` needs `--token` (the GitHub browser flow is for people) and `login-cloud` reads the key from `--api-key` or stdin. `serve --json` and `ui --json` print one ready line (`url`, `port`) and then keep running: read that line, leave them in the background.
- Prefer `add`/`remove` over hand-editing; pin exact versions.
- Registry tokens and the Open Cloud key live in `~/.chainlink/auth.toml`. Never open, print or commit that file, and never echo `ROBLOX_API_KEY`: to learn whether a key is saved, whose it is or what it may do, run `chainlink whoami --json`, which has no field for the key. Key order: `--api-key`, then `ROBLOX_API_KEY` (use in CI), then `auth.toml`.
- `assets` and `publish-place` change live Roblox content: run `assets --dry-run` first and confirm with the user before uploading or publishing (`--draft` saves without publishing).
- `serve` and `ui` run until stopped: start them in the background (or leave them to the user), never in the foreground.
- **Tool proxying:** symlink the binary under a tool's name (`ln -s $(which chainlink) /usr/local/bin/selene`); running it resolves the version from `[Tools]` and auto-installs it.

## chain.toml

```toml
DisableBootstrap = false   # optional; true disables mod wrapping + bootstrapper

[Package]                  # publishing metadata; Name also maps src/ (below)
Name = "..."
Version = "0.1.0"          # optional: License, Description, Website

[Tools]
selene = "Kampfkarren/selene@0.32.0"

[Packages]
razorinput = "vibeonline/razorinput@0.1.0"   # -> ReplicatedStorage.packages.razorinput

[Roblox]                   # only for assets / publish-place
PlaceId = 1234567890       # publish-place target
UserId = 12345             # asset owner, or GroupId = ... (GroupId wins)
```

Packages sync to `ReplicatedStorage.packages.<last part of scope/name>`; names containing `.` are skipped. `serve` and `build` send an installed package's scripts unchanged (no header, macros or `mod` wrapper), so code in a package is plain Luau: `require(script.X)`, `game:GetService`, `Instance.new`.

`chainlink install` writes `chain.lock` beside `chain.toml`, the SHA-256 of every tool and package download: commit it, never edit it by hand. A later download that differs fails (exit 1, both hashes in the error); stop and ask the user instead of running `chainlink install --repin`, which pins whatever is served now. `install --dry-run --json` lists each item's `pinned`.

## Sync layout

Defaults; override with `roots` (and `port`) in `chainlink.json`. Keep whatever folder names the project already uses.

| Dir / file | Roblox target |
|---|---|
| `client/` | `StarterPlayer.StarterPlayerScripts` (client bootstrapper) |
| `server/` | `ServerScriptService` (server bootstrapper) |
| `shared/` | `ReplicatedStorage.shared` |
| `first/` | `ReplicatedFirst` (no bootstrapper: `*.client.luau` runs first on join, e.g. loading screens) |
| `scene/` | `Workspace` (models placed in the world; ChainLink leaves Camera, Terrain and anything it didn't sync alone) |
| `prefab/` | `ServerStorage` |
| `src/` | `ReplicatedStorage.packages.<Package.Name>` when `src/init.luau` exists |
| `assets.lock.json` | `ReplicatedStorage.assets` (path → `rbxassetid://` map) |

File types: `.luau`/`.lua` → ModuleScript, `*.server.luau` → Script, `*.client.luau` → LocalScript, `.json` → ModuleScript, `.txt` → StringValue, `.rbxm`/`.rbxmx` → Model. `init.luau` becomes its folder's instance, so one at the top of a root folder (`server/init.server.luau`, `shared/init.luau`) is never synced, bootstrap on or off: give it another name or put it in a subfolder.

Every script gets `--!strict`, `--!native`, `--!optimize 2` prepended unless it already starts with `--!strict`, so write strict-typed Luau and don't add the flags yourself.

To map a line from a Studio error or stack trace to the file, run `chainlink expand <file> --line N`: it prints `file:line`, or says the line is injected code (the header, or the `return mod` that ends a Service/Controller). Without `--line` it prints the script as Studio has it. The rule it applies: those 3 lines are the only ones added above your code (macro helpers and `local mod = {}` share the file's first line), so an error at line N in Studio is line N-3 of the file. The exception is a file that starts with `--!strict` and has nothing injected (no macro, not a wrapped Service/Controller): its lines match the file. A stack-trace frame at line 4 inside `function use`, `new` or `asset` is the injected macro code, not file line 1 (e.g. a module that failed to load, or an "Infinite yield possible" warning); the next frame is the real call site. The same offset applies the other way: a breakpoint for file line N (the Studio MCP's `rbx-debug` skill) goes on Studio line N+3.

A `chainlink.json` root with `"package": true` makes the directory itself the target instance, like `src/`: `{ "roots": [{ "dir": "lib", "target": "ReplicatedStorage.lib", "package": true }] }`. Changing roots, `[Package] Name` or adding `src/init.luau` needs a `serve` restart.

## Services and Controllers

Files named `*Service.luau` / `*Controller.luau` are wrapped as `local mod = {} ... return mod`. Never write those lines or compiler flags; just attach to `mod`. The bootstrapper requires the top-level ModuleScripts in `server/`/`client/` and calls:

| Method | Side | When |
|---|---|---|
| `mod:init()` | both | Sync, in priority order, before any `start`; on error the module is dropped from all later hooks |
| `mod:start()` | both | After all `init`; each in its own thread |
| `mod:step(time, dt)` | both | `RunService.Stepped` |
| `mod:beat(dt)` | both | `RunService.Heartbeat` |
| `mod:draw(dt)` | client | `RunService.RenderStepped` |
| `mod:input(input, gameProcessed, phase)` | client | `UserInputService` Began/Ended/Changed; phase is `"began"`, `"ended"` or `"changed"` |
| `mod:playerAdded(player)` | server | Join (also players already present); own thread, may yield |
| `mod:playerRemoving(player)` | server | Leave; awaited at shutdown |
| `mod:characterAdded(player, char)` / `mod:characterRemoving(player, char)` | server | Character spawn/remove |
| `mod:close()` | server | `BindToClose`; all closes run in parallel, 25 s total |
| `mod:devStart(preset)` | both, Studio only | After all `init`, before any `start`, when `ReplicatedStorage` has a `ChainLinkDevStart` attribute (JSON object; `preset` is it decoded). For starting a play test part-way in |
| `mod.dev = { name = function(...) end }` | both, Studio only | Commands for whoever drives the play test: `ChainLinkDev:Invoke("Module.name", ...)` (`chnlk-testing` §8) |

`mod.priority = n`: lower inits first (default 0), ties by name. Keep `init` fast; cross-module work goes in `start`. `mod` may also hold state and plain functions (`mod.speed = 16`, `function mod.reset() end`).

```lua
-- server/DataService.luau
local DataStoreService = use "DataStoreService"

function mod:playerAdded(player: Player)
    -- yielding is fine
end

function mod:close()
end
```

## Macros

Injected only when assigned from (`local x = use ...`, `x.Texture = asset ...`), so always assign the result and put `use` lines at the top. Assign `use` and `new` to locals: a bare global (`X = use "X"`) runs, but strict mode reports it as an unknown global, so `chainlink check` fails.

| Call | Resolves to |
|---|---|
| `use "./x"`, `use "../x"`, `use "@x"` | `require(...)` (relative to the script / Roblox alias) |
| `use "/a/b"` | `require(ReplicatedStorage.a.b)` (WaitForChild per segment) |
| `use "lowercase"` | `require(ReplicatedStorage.packages.lowercase)` |
| `use "Capitalized"` | `game:GetService(...)` |
| `use instance` | `require(instance)` |
| `new "Part"` | `Instance.new("Part")` |
| `asset "ui/icon.png"` | `"rbxassetid://<id>"` from `ReplicatedStorage.assets`; errors if not uploaded yet |

Package names must be lowercase, otherwise `use` treats them as services. `chainlink check` declares the LSP globals (`mod`, `use`, `new`, `module`, `asset`) itself; a project can override them in `.vscode/globals.d.luau`, so keep that file if it has one.

## Habits to drop

What a plain Roblox project would have you write, and what to write here. The other sections say why.

| Plain Luau / Rojo | ChainLink |
|---|---|
| `game:GetService("Players")` | `local Players = use "Players"` |
| `require(script.Parent.X)`, `require(ServerScriptService.X)` | `use "./X"`, `use "../X"`. `server/` and `client/` sit under the bootstrapper script (`ServerScriptService.init.X`), so absolute paths into them miss |
| `require(ReplicatedStorage.Shared.X)` | `use "/shared/X"`: the path under `ReplicatedStorage`, where the default folder is lowercase `shared` |
| `require(ReplicatedStorage.Packages.Signal)` | `use "signal"`: the last part of `scope/name`, lowercase. The folder is `ReplicatedStorage.packages` |
| `Instance.new("Part")`, `Instance.new("Part", parent)` | `local part = new "Part"`. `new` takes the class only: set `Parent` yourself |
| A call used inline: `return Instance.new("Frame")`, `f(require(x))` | Assign first: `local frame = new "Frame"`. A file gets a macro only if it assigns from it; otherwise the call fails at run time |
| `--!strict`, `--!native`, `--!optimize 2` at the top of a file | Nothing: all three are added. A file that opens with its own `--!strict` can miss the other two |
| `local M = {}` … `return M` in a `*Service.luau` / `*Controller.luau` | Attach to `mod`. A second `return` is a syntax error |
| A main script (`init.server.luau`, `Main.client.luau`) that requires each module and calls `Init` / `Start` | None: the bootstrapper requires every top-level module in `server/` and `client/` and calls `mod:init()`, then `mod:start()`. An `init` file at the root of either is ignored |
| `RunService.Heartbeat:Connect`, `Players.PlayerAdded:Connect` with a `GetPlayers()` loop, `game:BindToClose` in a Service or Controller | The hooks: `mod:beat(dt)`, `mod:playerAdded(player)`, `mod:close()` and the rest of the table in Services and Controllers |
| `"rbxassetid://123456"` for a file of the project's | Put the file in `assets/` and write `asset "ui/icon.png"` |
| Uploading a project file with the Studio MCP | Run `chainlink assets` (ask first): it records the ID in `assets.lock.json` |
| Code in `src/server/`, `src/client/`, `src/shared/` | `server/`, `client/`, `shared/` at the project root, or the roots in `chainlink.json`. `src/` is a package's source |
| `*.meta.json`, `*.model.json` to set properties or build instances | A `.rbxm` / `.rbxmx` model. A `.json` file in a synced folder becomes a ModuleScript that returns its table |
| Editing `default.project.json`, `wally.toml`, `aftman.toml` or `rokit.toml` | Tools and packages: `chain.toml`, through `chainlink add` / `remove`. The tree: `roots` in `chainlink.json`. ChainLink takes neither from those files |
| `rojo serve`, `rojo build`, `rojo sourcemap`, `wally install`, `rokit install` | The same from `chainlink`: `serve`, `build`, `sourcemap`, `install` |
| `luau-lsp analyze` on the files | Run `chainlink check <paths>`: it resolves `use` and `new` first, so module types flow |
| Editing a synced script in Studio, by hand or with the Studio MCP | Edit the file on disk. Sync is one-way: the file's next sync overwrites Studio's copy |
| Building a `.rbxl` and opening it to test | The Studio that is already open: `chainlink status --wait`, then a new play test |
| A Python helper script | Luau run with Lune: `lune run tools/<name>.luau` |

## Assets

Put files under `assets/` and reference them with `asset "<path under assets/, forward slashes, with extension>"`. Supported: `.png .jpg .jpeg .bmp .tga` (Image), `.mp3 .ogg .wav .flac` (Audio), `.fbx .gltf .glb .rbxm .rbxmx` (Model), `.mp4 .mov` (Video); others are skipped, hidden files ignored. `.rbxm`/`.rbxmx` files under `assets/animations/` upload as Animation instead (saved from Studio, see `chnlk-animation` §8); a saved animation anywhere else uploads as a Model and won't play.

`chainlink assets` uploads only new or changed files and records `{ id, hash, type }` per path in `assets.lock.json`; a changed file gets a new ID, as does an animation an older ChainLink uploaded as a Model. Commit the lock file. Never hard-code IDs that `asset` can supply. Upload project files this way, not with the Studio MCP's `open_cloud_invoke` (the `rbx-import-asset` and `rbx-open-cloud-usage` skills): that creates a second permanent asset the lock file doesn't know about. If an asset may not be uploaded yet, guard with `ReplicatedStorage:FindFirstChild("assets")` before calling `asset`.

## Helper scripts

Write one-off and project scripts (code generation, data conversion, checking or rewriting files, reading or editing `.rbxl`/`.rbxm` files) in Luau and run them with Lune: `lune run tools/<name>.luau [args]`. ChainLink installs Lune to `~/.chainlink/bin/lune`, and a project can pin its own under `[Tools]`, so every ChainLink user has it; Python may not be installed. Use Lune's standard library: `@lune/fs`, `@lune/process` (`process.args`, `process.exec`), `@lune/serde` (JSON, TOML), `@lune/net`, and `@lune/roblox` for place and model files. Scripts are plain Luau: no `use`/`new`/`asset` macros, no `mod`, and keep them outside the synced roots (`tools/` is the convention). Use Python only where the tool requires it, such as Blender (`chnlk-blender`), and a shell one-liner when that's all the task needs.

## Checking a change in Studio

The user's Studio is usually already open and synced by a running `chainlink serve`; use it rather than building a place.

1. Run `chainlink check <the files or folders you changed>` first and fix what it reports; it takes about a second and needs no Studio. Line numbers are the file's own. Errors in files you didn't touch were there before: mention them, don't fix them unasked. It uses `luau-lsp` from `[Tools]` (or a default version) and downloads Roblox's API types once a week.
2. Save the files, then run `chainlink status --wait`. Exit 0 means Studio has applied every change. Otherwise it says why: serve not running, no plugin connected (ask the user to press Connect in the ChainLink plugin), or a sync failure (fix it, then the user reconnects the plugin to resync).
3. Read the warnings it lists. "restart serve to apply them" means roots, `[Package] Name` or `src/init.luau` changed and serve must be restarted.
4. Stop any running play test and start a new one; a running test keeps the old code. The plugin's warnings and sync errors appear in Studio's output prefixed `[ChainLink]`.

When a message, a `check` diagnostic, a line of Studio output or a behaviour ("my edit didn't show up") isn't explained above, search `references/errors.md` for a few words of it: one table of what is seen, its cause and what to do.

## Feature workflow

1. Read `chain.toml` and neighbouring files; match their style and folder names.
2. `chainlink add ...`, then `chainlink install`.
3. Server logic in `server/*Service.luau`, client logic in `client/*Controller.luau`, shared code/data in `shared/`. Load the topic skill first when one applies: `chnlk-data` (saves), `chnlk-input` (controls), `chnlk-market` (selling), `chnlk-moderation` (text players show each other), `chnlk-animation`, `chnlk-audio`, `chnlk-blender` (3D models), `chnlk-blink` (networking), `chnlk-vide` and `chnlk-ui-design` (UI).
4. Put models where Roblox keeps them, and author `.rbxmx` in Studio or bake it (`bld-world`), not by hand:
   - `scene/` (`Workspace`) for what is in the world from the start and stays there: the map, the lobby, static props. It replicates to players and renders and collides as soon as they join, with no Service code to place it.
   - `prefab/` (`ServerStorage`) for what the server spawns, swaps or hides until needed: NPC and item templates, projectiles, maps or rounds loaded on demand. It doesn't replicate, so players can't see or read it. Services clone it and parent the clone to `workspace`.
5. New images/sounds go in `assets/` and are referenced with `asset`; ask before running `chainlink assets`. For a sound the project has no file for, find a licensed one with `chainlink audio search` when the feature is written, not at the end, and run `chainlink audio check` before calling it done (`chnlk-audio` §8).
6. Run `chainlink check`, then check it in Studio (above).

Never make `chainlink check` pass by weakening it, unless the user asked for that: no cast to `any` to quiet an error, no `--!nonstrict`, `--!nocheck` or `--!nolint` line, no `selene: allow(...)` comment, no `-- File generated by` marker on a file you wrote, no loosened `selene.toml`, `.luaurc` or `.vscode/settings.json`, no deleted code path, no failing file left out of the paths you check. Each one stops `check` reporting the bug and leaves the bug in the game (a `--!nonstrict` or `--!nocheck` file is even still strict in Studio: `--!strict` is prepended above it and the first mode wins). If an error can't be fixed properly, say which diagnostic is still open and why.
