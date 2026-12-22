<!-- chainlink:start -->
<!-- Written by `chainlink skills --project`, which replaces everything between these markers when it runs again. -->
## ChainLink

This is a Roblox project built with ChainLink (https://github.com/Sawblade-Entertainment/tool-chainlink): a tool and package manager, a sync server for Roblox Studio and a Luau flavor. Read the `chnlk` skill in `.claude/skills/chnlk/SKILL.md` before changing code. The other `chnlk-*` skills in `.claude/skills/` cover Roblox topics such as UI, networking, security and testing.

- `chain.toml` lists the project's tools and packages. Change them with `chainlink add` and `chainlink remove`, then run `chainlink install -y`.
- `chainlink install` writes `chain.lock`, the SHA-256 of every tool and package download. Commit it with `chain.toml` and never edit it by hand. If `install` fails with a SHA-256 mismatch, stop and tell the user: don't delete the lock or run `install --repin` on your own.
- `chainlink serve` syncs `client/`, `server/`, `shared/`, `first/`, `scene/`, `prefab/` (and `src/`) into Studio. Edit the files on disk: edits made to synced scripts in Studio are lost the next time the file syncs.
- After editing, run `chainlink check <changed files or folders>` and fix what it reports. It type-checks (strict) and lints without Studio, with the files' own line numbers, and exits 1 on errors.
- Don't make `chainlink check` pass by weakening it unless asked: no cast to `any` to quiet an error, no `--!nonstrict`, `--!nocheck` or `--!nolint`, no `selene: allow` comment, no loosened `selene.toml` or `.luaurc`, no deleted code path, no failing file left out of the paths you check. Fix the error, or say which diagnostic is still open and why.
- Then run `chainlink status --wait` before testing in Studio. It returns once Studio has applied every change, and exits 1 if serve or the Studio plugin isn't running or a change failed to sync. It also lists recent serve warnings, such as one asking for a serve restart. A play test that is already running keeps the old code, so stop it and start a new one.
- Scripts are ChainLink-flavored Luau. Don't add `--!strict` or `--!native` headers. In `*Service.luau` and `*Controller.luau` files, don't write `local mod = {}` or `return mod`; attach functions to `mod`. `use`, `new` and `asset` are macros: always assign their result.
- To map a line number from a Studio error or stack trace to the file, run `chainlink expand <file> --line N`. The rule it applies: an error at line N in Studio is at line N-3 of the file (line N if the file starts with `--!strict` and nothing was injected).
- Write helper scripts in plain Luau (no macros) under `tools/` and run them with `lune run tools/<name>.luau`, not Python: ChainLink installs Lune for every user. Python only where a tool requires it, such as Blender.
- `chainlink assets` and `chainlink publish-place` change live Roblox content. Run `chainlink assets --dry-run` first, and ask before uploading or publishing.
- Every `chainlink` command takes `--json`: one line of JSON on stdout, errors as `{"error", "usage", "code"}` on stderr, no prompts (so `install` needs `-y`). Branch on `code` (`serve-not-running`, `not-a-project`, ...; `check` and `status` put theirs in the result), not on the message: codes are never renamed. `chainlink help --json` lists every command, flag and error code. Exit codes: 0 success, 1 failure, 2 bad usage.
- Never open, print or commit `~/.chainlink/auth.toml` or a `ROBLOX_API_KEY`. To find out whether a key is saved and whose it is, run `chainlink whoami`, which never prints one.
- Sounds: `chainlink audio search <words> --type sfx|music` finds licensed sounds any experience may play, and `chainlink audio check` checks that every sound ID in the project loads. Don't leave a sound ID at `0`.
<!-- chainlink:end -->
