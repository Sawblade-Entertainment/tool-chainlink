# Usage Guide

ChainLink provides a suite of commands to manage your project's dependencies and environment.

## Project Lifecycle

### Initializing a Project
To start a new project with ChainLink:
```bash
chainlink init
```
This creates a `chain.toml` file and two empty folders:
- `client/`: Client-side scripts.
- `server/`: Server-side scripts.

Create any of these other folders when you need them:
- `shared/`: Shared modules, synced to `ReplicatedStorage.shared`.
- `prefab/`: Models (`.rbxm`/`.rbxmx`) synced to `ServerStorage`.
- `assets/`: Images, audio, models, animations and videos for `chainlink assets` to upload.

`serve` also syncs a `first/` folder, if you create one, straight into `ReplicatedFirst` with no bootstrapper. Put loading screens there: a `*.client.luau` in `first/` runs as soon as the player joins, before the rest of the game has replicated.

A `scene/` folder, if you create one, syncs straight into `Workspace`. Put models (`.rbxm`/`.rbxmx`) there that should sit in the world from the start, rather than in `prefab/` to be cloned at runtime. Serve only replaces or removes what it synced: `Camera`, `Terrain` and anything you built in Studio stay as they are.

`init` also initializes a Git repository if one doesn't already exist.

### Installing Dependencies
To install all tools and packages listed in your `chain.toml`:
```bash
chainlink install
```

Before downloading anything that isn't already in your global cache (`~/.chainlink`), ChainLink lists it and asks for confirmation. Pass `-y` (or `--yes`) to skip the prompt, e.g. in CI or scripts. Without a terminal to answer, `install` stops and asks you to re-run with `-y`:
```bash
chainlink install -y
```

Output is colored when writing to a terminal. Set `NO_COLOR=1` to turn colors off, or `FORCE_COLOR=1` to force them on.

## Managing Dependencies

### Adding Tools and Packages
You can add dependencies using the `add` command.

**Adding a Tool:**
```bash
chainlink add owner/repo@tag --tool
# Example: chainlink add Kampfkarren/selene@0.32.0 --tool
```

**Adding a Package:**
```bash
chainlink add scope/name@version --package
# Example: chainlink add vibeonline/razorinput@0.1.0 --package
```

### Removing Dependencies
To remove a tool or package:
```bash
chainlink remove name
```

## Advanced Commands

### The Roblox Studio Plugin
The ChainLink plugin for Roblox Studio is installed by `chainlink self-install`.

### Syncing Assets
Put images, audio, models, animations and videos in an `assets/` directory, then upload them to Roblox:
```bash
chainlink assets
```

Supported files: `.png`, `.jpg`/`.jpeg`, `.bmp`, `.tga` (uploaded as Images), `.mp3`, `.ogg`, `.wav`, `.flac` (Audio), `.fbx`, `.gltf`, `.glb`, `.rbxm`, `.rbxmx` (Models) and `.mp4`, `.mov` (Videos). Other files are skipped with a warning, and hidden files are ignored.

`.rbxm` and `.rbxmx` files under `assets/animations/` (including subfolders) upload as Animations instead of Models. To get one, save the animation in Studio's Animation Editor, which stores it as a `KeyframeSequence` (or `CurveAnimation`) in `ServerStorage`, then right-click it in the Explorer and choose **Save to File**. Reference it like any other asset, for example `asset "animations/Run.rbxm"`. An animation saved anywhere else in `assets/` uploads as a Model and won't play.

Only new or changed files are uploaded; IDs are kept in `assets.lock.json`. A changed file becomes a new asset with a new ID, and so does an animation that an older version of ChainLink uploaded as a Model, since Roblox can't change an asset's type. Use `--dry-run` to see what would be uploaded. Use the [`asset` macro](../luau%20flavor/macros.md) to reference uploads from code.

Assets are owned by the `UserId` or `GroupId` in the `[Roblox]` section of `chain.toml`. Save an Open Cloud API key first with `chainlink login-cloud`; see [Configuration](../setup/configuration.md) for the permissions it needs.

### Checking Your Credentials
See what ChainLink would authenticate with, without opening `~/.chainlink/auth.toml`:
```bash
chainlink whoami             # asks Roblox whose the Open Cloud key is
chainlink whoami --offline   # only says what is saved
```

It prints whether an Open Cloud API key is present and where it comes from (`--api-key`, `ROBLOX_API_KEY` or the key `login-cloud` saved), the key's name, the Roblox user it acts as, its scopes and when it expires, and which package registries have a saved token. It never prints a key or a token, in text or with `--json`. It exits 1 when nothing is saved at all, or when Roblox refuses the key (unknown, disabled, expired, or not allowed from your IP address); the result then carries the code `cloud-key-missing` or `cloud-key-rejected`.

### Finding and Checking Sounds
Search the Creator Store's audio from the terminal. It needs no API key:
```bash
chainlink audio search coin pickup --type sfx
chainlink audio search boss battle --type music --min-seconds 60 --limit 10
```

By default the search covers only the catalogs Roblox licenses for use in any experience (Pro Sound Effects, APM Music, DistroKid, Monstercat and Symphonic). `--all` searches everything on the Creator Store, and `--creator <user id>` one uploader. Each result is an `rbxassetid://` ID with its title, length and catalog. Listen to a sound before you use it: the title is all the search knows about how it sounds.

Then check that the sounds a project uses can load:
```bash
chainlink audio check                       # the whole project
chainlink audio check 9125629454 client/    # IDs, files or folders
```

With no arguments it checks every `rbxassetid://` ID in the Luau of the synced folders, and every audio file in `assets.lock.json`. IDs of other kinds of asset (images, meshes) are skipped. Each sound gets a status:

| Status | Meaning |
| :--- | :--- |
| `ok` | On the Creator Store, so any experience may play it (`public`), or an approved upload that your Open Cloud key's owner can read (`owned`) |
| `empty` | The ID is `0`: a placeholder that plays nothing |
| `private` | Not on the Creator Store, and your key can't read it: someone else's upload, which loads only if its owner shares it with the experience |
| `moderated` | Your upload, but rejected or still in review by Roblox's moderation, or archived |
| `unverified` | Not on the Creator Store, and no Open Cloud key is saved to look further (`chainlink login-cloud`) |
| `not-audio` | An ID passed as an argument that is another kind of asset |
| `error` | The lookup failed |

It exits 1 if any sound is not `ok`. An `ok` means Roblox would serve the sound to the experience; it does not replace hearing it in a play test.

### Publishing a Place
Publish a place file to the place set by `PlaceId` under `[Roblox]` in `chain.toml`:
```bash
chainlink publish-place game.rbxl      # or game.rbxlx
chainlink publish-place                # build this project as .rbxl and publish it
chainlink publish-place --place 123    # override PlaceId
chainlink publish-place --draft        # save a new version without publishing it
```

### Claude Code Skills
Install the ChainLink skills that ship with ChainLink. They teach Claude Code general Roblox development in a ChainLink project, and are all named `chnlk-*`:

| Skill | Covers |
|---|---|
| `chnlk` | The `chainlink` CLI, `chain.toml`, sync layout, Services/Controllers, the `use`/`new`/`asset` macros, assets |
| `chnlk-blink` | Blink `.blink` networking definitions and the generated modules |
| `chnlk-vide` | Vide UI views, sources and effects |
| `chnlk-ui-design` | Layout, hierarchy, color, motion, mobile and accessibility rules for Roblox UI |
| `chnlk-input` | Controls with razorinput: one InputController, bindings for every device, mobile controls, prompts, sending input as intent |
| `chnlk-security` | Remote validation, rate limits, movement checks, responding to exploiters |
| `chnlk-moderation` | Text filtering, `TextChatService`, `PolicyService`, player-made content, content ratings |
| `chnlk-performance` | Streaming, part budgets, leaks, remote rates, mobile quality tiers |
| `chnlk-testing` | Testing a ChainLink project: specs on disk, macros in tests, multi-client and bot tests |
| `chnlk-data` | Player saves with razordata: a DataService, session locking, migrations, budgets, leaderboards, MemoryStore |
| `chnlk-market` | Selling with razormarket: developer products, game passes, subscriptions, prices, Roblox Plus |
| `chnlk-audio` | Sounds, SoundGroups, client vs server playback, the Audio API |
| `chnlk-animation` | Animators and tracks, priorities, which side plays what, gameplay timing vs markers, procedural animation, animation IDs |
| `chnlk-blender` | 3D models in Blender (Blender MCP or headless) from reference images: budgets, natural vs manufactured shapes, texturing and baking, FBX export to `assets/`, review against the references and in Studio |

They are written to work alongside the skills built into the Roblox Studio MCP (`rbx-unit-test`, `rbx-network-simulator`, `rbx-perf-profiling`, `rbx-scene-analysis`, `rbx-device-simulator-lua` and others) and point to them for what those cover.

```bash
chainlink skills                        # every skill, into ~/.claude/skills (all your projects)
chainlink skills --project              # into ./.claude/skills (this project; commit it to share with your team)
chainlink skills --path ~/x/skills      # into another skills directory
chainlink skills chnlk chnlk-vide       # only the skills you name
```

With `--project`, ChainLink also writes a short ChainLink section to the project's `AGENTS.md` (creating the file if needed) for coding agents that read `AGENTS.md`: where the skills are, how the Luau flavor differs, and to run `chainlink status --wait` before testing in Studio. The section sits between `<!-- chainlink:start -->` and `<!-- chainlink:end -->` and is replaced when you run the command again; the rest of the file is left alone.

`--project` also makes the project's `CLAUDE.md` import `AGENTS.md`, because Claude Code reads `AGENTS.md` by itself only when the project has no `CLAUDE.md`, and older versions never do. A missing `CLAUDE.md` is created with the one line `@AGENTS.md`. An existing one that doesn't import `AGENTS.md` gets that line added at the top and is otherwise unchanged. One that already imports it (or is a link to `AGENTS.md`) is left as it is, so running the command again changes nothing. With `--json`, the result's `agents_file` and `claude_file` fields say what happened to each file: `created`, `added`, `updated` (`AGENTS.md` only), `up_to_date` or `left_alone`.

The skills are built into the `chainlink` binary, so this works offline and installs the versions that match your ChainLink. A skill that is already installed and matches is left alone, and one that differs (because you edited it, or it came from another ChainLink version) is skipped; pass `--force` to replace it. After `chainlink update`, run `chainlink skills --force` to bring installed skills up to date.

ChainLink v0.2.5 and v0.2.6 installed these skills under older names (`chainlink`, `blink`, `vide`, `roblox-*`, and `chainlink-model`, now `chnlk-blender`) along with `roblox-builder`, `roblox-combat` and `roblox-game-design`, which are no longer bundled. `chainlink skills` removes any of those it finds that are unchanged from what those versions installed, and keeps (and lists) ones you edited or linked, which you can delete yourself. `--path` takes the skills directory itself; if it names a `.claude` directory, the skills go in its `skills/` folder. Flags can use one or two dashes (`-project` or `--project`).

### Serving
Start the ChainLink server for integrated development:
```bash
chainlink serve
chainlink serve -p 8014   # listen on another port (also --port)
```
`serve` listens on the `port` in `chainlink.json`, or 8013. `-p` overrides it for this run, for example to serve two projects at once; set the plugin's Server URL to match (`http://localhost:8014`), and pass the same `-p` to `chainlink status`.

While a Studio is connected, the plugin locks the place to it so Team Create collaborators can't sync into the same place at once and overwrite each other. The lock is a `ChainLinkLock` attribute on `ServerStorage`, which Team Create shares with everyone in the place. Another Studio that tries to connect (including a second Studio window of your own) shows "Locked by <user>" and won't sync until the holder disconnects. The lock is refreshed every 10 seconds and released on Disconnect or when Studio closes; one left behind by a Studio that crashed is ignored after 30 seconds. If two people connect at the same moment, the earlier one keeps the lock and the other stops before syncing anything. A plugin that is kept out tells your `chainlink serve` who holds the lock, so `chainlink status` says `locked by <user>` instead of `no plugin connected` (with `--json`, `code` is `place-locked` and the plugin's entry in `clients` has `lockedBy`).

### Checking
Type-check and lint the project without opening Studio, for example before syncing a change or from a script or coding agent:
```bash
chainlink check                  # the whole project
chainlink check client shared/X.luau   # only these files and folders
chainlink check --json           # the result as one line of JSON
```
`check` runs `luau-lsp analyze` in strict mode (the mode `chainlink serve` gives every script) with a sourcemap of the project, Roblox's API types and the ChainLink globals. It checks a temporary copy of your scripts in which each `use "..."` and `new "..."` with a plain string, and each `use(instance)` such as `use(script.Parent.X)`, is replaced by what it resolves to at runtime (a `require`, `game:GetService` or `Instance.new`), so modules and their exported types are known; line numbers in the report are your files' own. Like the editor, it types `game`, `script` and services as `any` unless your `.vscode/settings.json` turns on luau-lsp's `fflags.enableNewSolver`. Scripts written by a code generator (those stamped `-- File generated by ...` near the top, such as Blink's networking modules) are not reported on, though other scripts still see their types. When `chain.toml` lists `selene` and the project has a `selene.toml`, it also lints with selene. Problems print as `file:line:col: severity[code]: message`, and the command exits 1 when there are errors (warnings alone exit 0).

It uses the `luau-lsp` tool from `[Tools]`, or `JohnnyMorganz/luau-lsp@1.70.1` when there is none, and downloads Roblox's API types to `~/.chainlink/cache` once a week. A `.luaurc` in the project still sets its own language mode and aliases, and `.vscode/settings.json` is passed to luau-lsp. A project that was never checked in strict mode can report many errors at first; pass the files you changed to see only theirs.

### Expanding a script
`serve` and `build` change every script before Studio gets it: they add a three-line header (`--!strict`, `--!native`, `--!optimize 2`), put the helper for each [macro](../luau%20flavor/macros.md) the script assigns from on its first line, and wrap `*Service.luau` and `*Controller.luau` files as `local mod = {} ... return mod`. To see the result, or to find which line of your file a Studio error is about:
```bash
chainlink expand server/DataService.luau             # the script as Studio has it
chainlink expand server/DataService.luau --line 12   # prints server/DataService.luau:9
chainlink expand server/DataService.luau --json      # source, offset, macros, wrapped, ...
```
`expand` runs the transform `serve` and `build` run, with the project's settings (so `DisableBootstrap = true` shows no wrapper), and what it prints is what they send. Run it in the project folder. The script goes to stdout exactly as Studio gets it, and one line on stderr says where the script is in Studio and how its line numbers relate to the file's.

`--line N` takes a line number from Studio's Output or a stack trace and prints `file:line` instead of the script. A line that is not in your file is named instead: `header` for the three lines added above it, `mod wrapper` for the `return mod` added after the last line of a Service or Controller. Studio line 4 is line 1 of your file, but the macro helpers and `local mod = {}` start that line, so `expand` adds a note when the script has them: a stack frame there named `use`, `new` or `asset` is the helper. A line past the end of the script is an error (exit 1): Studio has another version of the file.

With `--json` the result has `file`, `instance` (the script's path in Studio, as a stack trace names it), `class`, `offset` (a Studio line is the file's line plus `offset`: 3, or 0 for a file that starts with `--!strict` and has nothing injected), `macros` (the helpers injected), `wrapped`, `lines` and `source`. With `--line` it also has `line`, with `studio`, `kind` (`source`, `header` or `mod_wrapper`), `file_line` and `location` for a `source` line, `injected` (`macro_helper`, `mod_wrapper`) when injected code shares that line, and `text`.

The file must be a `.luau` or `.lua` script; anything else is a usage error (exit 2). A script that `serve` doesn't sync is an error too (exit 1) that says why: a helper script in `tools/`, for example, is never sent to Studio, so nothing is added to it, it has no macros and its line numbers are its own. For a script in an installed package (given by its path under `~/.chainlink/packages`), `expand` prints the file unchanged: `serve` and `build` both send a package's scripts as they are.

### Scripts and agents

Every command takes `--json` and `-h`, so a script or coding agent can drive ChainLink without scraping text:

```bash
chainlink help --json              # every command, flag, default and exit code
chainlink check -h --json          # one command's usage and flags
chainlink install --dry-run --json # what would be downloaded, before `install -y`
chainlink add Owner/Repo@v1.0.0 --tool --json
```

With `--json` a command prints its result as one line of JSON on stdout, and status lines and warnings go to stderr. An error is printed to stderr as `{"error": "...", "usage": "...", "code": "..."}`, where `code` names the kind of failure and is never renamed: [Error codes](errors.md) lists them. Commands never prompt in this mode: `install` needs `-y`, `login` needs `--token` and `login-cloud` takes the key from `--api-key` or stdin. Exit codes are 0 for success, 1 for failure (a failed `check` or `audio check`, an out-of-sync `status` and a `whoami` with nothing usable too, with the result on stdout) and 2 for bad usage. Field names are stable; new fields may be added. `serve --json` and `ui --json` print one line (`url`, `port`) once they are listening and then keep running.

### Sync status
Check whether Studio has applied every change `chainlink serve` has picked up, for example before a play test or from a script or coding agent:
```bash
chainlink status                 # report once; exits 1 if Studio is behind
chainlink status --wait          # wait until Studio has every change (up to --timeout, default 30s)
chainlink status --json          # the same report as JSON
chainlink status -p 8014         # ask a serve started with -p 8014
```
It reports whether serve is running, which ChainLink plugins are connected and how many changes each has not applied yet, sync errors the plugin hit, and serve's recent warnings (such as a change that needs a serve restart). It exits 0 only when nothing is waiting in serve and every connected plugin has applied every change. Plugins installed before this command can't report sync errors, and older ones don't report a place lock either; run `chainlink self-install` and restart Studio to update yours.

### Dashboard
Open a dashboard of your setup and the current project in your browser:
```bash
chainlink ui
```
It shows whether ChainLink, your `PATH` and the Studio plugin are set up, whether an Open Cloud key is saved, and, from a project folder, the tools and packages in `chain.toml`, whether live sync is running, and which files in `assets/` still need uploading. The page refreshes itself while it is open.

Where something is missing, a button runs the command that fixes it, and its output streams into a panel at the bottom of the page:

| Button | Runs |
| --- | --- |
| Install / Add to PATH / Install plugin | `chainlink self-install` |
| Save (Open Cloud API key) | `chainlink login-cloud`, with the key passed on stdin |
| Start / Stop (live sync) | `chainlink serve` |
| Install (dependencies) | `chainlink install -y` |
| Upload (assets) | `chainlink assets`, after asking you to confirm |
| Create a project here | `chainlink init`, after asking you to confirm |
| Update | `chainlink update` |

One command runs at a time, except live sync, which keeps running alongside the others until you stop it. Press Ctrl+C in the terminal to stop the dashboard; it also stops anything it started.

The dashboard only listens on `127.0.0.1`, refuses requests from other websites, and the link it opens carries a token that changes every run. Use `--no-open` to print the link instead of opening a browser, and `--port <n>` to pick the port.
