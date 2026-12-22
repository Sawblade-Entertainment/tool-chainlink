<!-- Generated from the codes declared in src/errcodes.go. Don't edit this page: change the declarations, then run `go test -run TestErrorCodesPage -args -write-error-codes` in src/. The same test fails when the page and the declarations differ. -->
# Error codes

With `--json`, a command that fails prints one line of JSON on stderr:

```json
{"error": "checking sync status: chainlink serve is not running on 127.0.0.1:8013 (...)", "code": "serve-not-running"}
```

- `error` is a message for people. It may be reworded, so don't match its text.
- `code` names the kind of failure. Branch on it: a code is unique and is never renamed or given another meaning. New codes may be added.
- `usage` is the command's usage line, present when the command was called wrongly (exit code 2).

A failure that a caller would not handle differently from any other has no code, and then the `code` field is absent: read the message.

`chainlink check` and `chainlink status` exit 1 with their result on stdout and nothing on stderr when the check fails or Studio is out of sync. The result's own `code` field then says why (the rows below that start with "`check` result" or "`status` result"), and is absent when all is well. `chainlink assets` prints both: the result on stdout, with a `code` for each entry of `failed` that has one, and `upload-failed` on stderr.

`chainlink help --json` lists the same codes under `error_codes`, each with its `meaning` and `action`.

| Code | Meaning | What to do |
| --- | --- | --- |
| `usage` | The command was called with a flag or argument it doesn't take, or without one it needs (exit 2). | Fix the call from the `usage` line of the error, or read `chainlink <command> -h --json`. |
| `unknown-command` | There is no command by that name (exit 2). | Use one of the commands the message lists; `chainlink help --json` describes them. |
| `confirmation-required` | `install` has something to download and can't ask first: it never prompts with `--json` or without a terminal (exit 2). | Run `chainlink install --dry-run --json` to see the downloads, then `chainlink install -y`. |
| `not-a-project` | The working directory has no `chain.toml`, so it is not a ChainLink project. | Run the command in the project folder, or make the folder a project with `chainlink init`. |
| `already-a-project` | `init`: the folder already has a `chain.toml`. | Nothing to create: the project exists. Change it with `chainlink add` and `chainlink install`. |
| `invalid-chain-toml` | `chain.toml` is there but could not be read as TOML, or a table in it has the wrong shape. | Fix `chain.toml` at the place the message names. |
| `invalid-spec` | A tool or package spec is not written as `owner/repo@tag` or `scope/name@version`. | Correct the spec, in the command or in `chain.toml`. |
| `missing-setting` | A value the command needs is not set in `chain.toml`: `PlaceId`, `UserId` or `GroupId` under `[Roblox]`, or `Name` and `Version` under `[Package]`. | Add the setting the message names to `chain.toml`, or pass the flag it names (such as `--place`). |
| `serve-not-running` | No `chainlink serve` answers on the port (chainlink.json's, 8013, or the one passed with `-p`). | Start `chainlink serve` in the project folder and leave it running (`serve --json` prints one line once it listens), or pass its port with `-p`. |
| `serve-token-rejected` | A `chainlink serve` answers on the port but rejects the token in this folder's `chainlink.json`; it is probably another project's serve. | Run the command in the folder that serve was started in, or pass this project's port with `-p`. |
| `serve-outdated` | The `chainlink serve` on the port is from an older ChainLink that can't report its status. | Stop it and start `chainlink serve` again with the current `chainlink`. |
| `port-in-use` | `serve` or `ui` could not listen because the port is taken, usually by a `chainlink serve` that is already running. | Use the serve that is running (`chainlink status` reports on it), stop it, or pick another port with `-p`. |
| `plugin-not-connected` | `status` result: serve is running but no Studio plugin is connected to it. | Ask the user to open the place in Studio and press Connect in the ChainLink plugin, then run `chainlink status --wait`. |
| `place-locked` | `status` result: no plugin is connected because another Studio holds the place's ChainLink lock; `lockedBy` of that entry in `clients` names its user. | Tell the user who holds the lock. Once that Studio disconnects (or 30 seconds after it closes) the user can press Connect; then run `chainlink status --wait`. |
| `sync-failed` | `status` result: a connected plugin could not apply a change; `error` of that entry in `clients` says why. | Fix the cause, then ask the user to Disconnect and Connect in the ChainLink plugin, which syncs everything again. |
| `sync-pending` | `status` result: a plugin is connected but Studio does not have every change yet, or serve is still reading changes. | Run `chainlink status --wait`; if it was waiting already, raise `--timeout`. |
| `check-failed` | `check` result: luau-lsp or selene reported at least one error; `diagnostics` lists them. | Fix each diagnostic whose `severity` is `error`, then run `chainlink check` again. |
| `tool-missing` | A tool the command runs (luau-lsp, selene, lune or another from `chain.toml`) has no usable install: its folder holds no executable, or installing it failed for a reason that has no code of its own. | Read the message. If the install is broken, delete the tool's folder under `~/.chainlink/tools` and run the command again to reinstall it. |
| `audio-check-failed` | `audio check` result: at least one sound ID would not load; `sounds` lists every ID with its `status`, and a `problem` for the ones that are not `ok`. | Replace each ID whose `status` is `empty`, `private` or `not-audio` (`chainlink audio search` finds sounds any experience may play), wait for or re-upload a `moderated` one, then run `chainlink audio check` again. |
| `registry-token-missing` | No token for the package registry was passed or saved. | Pass `--token <token>`, or ask the user to run `chainlink login` (it may need a browser). |
| `registry-token-rejected` | The package registry refused the token (HTTP 401 or 403). | Ask the user to run `chainlink login` again or pass a valid `--token`, and check that the account may publish under the package's scope. |
| `cloud-key-missing` | No Roblox Open Cloud API key was passed, set in `ROBLOX_API_KEY` or saved. | Pass `--api-key <key>`, set `ROBLOX_API_KEY`, or ask the user to run `chainlink login-cloud`. |
| `cloud-key-rejected` | Roblox refused the Open Cloud API key (HTTP 401 or 403): it is wrong, expired, limited to other IP addresses, or lacks a permission for this place or creator. | Ask the user to check the key at create.roblox.com/dashboard/credentials (`chainlink login-cloud` lists what it needs) and to save the corrected key. |
| `network-error` | A server could not be reached: no connection, a DNS failure or a timeout. | Check the connection and any proxy settings, then run the command again. |
| `download-failed` | A download was answered with an error status, or was not the file expected. | Run the command again later; the message has the server's status. |
| `rate-limited` | GitHub refused the request (HTTP 403 or 429), usually because the hourly limit for requests without a token was reached. | Set `GITHUB_TOKEN` to a GitHub token, or wait and run the command again. |
| `not-found` | The tool release, package or version asked for does not exist on GitHub or in the package registry. | Check the owner or scope, the name and the version of the spec, in `chain.toml` or the command. |
| `no-platform-asset` | The release exists but has no file for this operating system and CPU. | Use a version of the tool that publishes a build for this platform. |
| `verification-failed` | A download is not the file it should be: its SHA-256 differs from what `chain.lock` pins, the release's `SHA256SUMS` lists, GitHub reports or this chainlink was built to expect, or the release no longer has the pinned file. Nothing was installed. | Stop and tell the user; don't retry around it or remove the pin. If the file was replaced upstream on purpose, `chainlink install --repin` pins the new one. |
| `cache-differs-from-lock` | A cached tool or package was installed from a different file than `chain.lock` pins. A cached tool in that state is not run. | Run `chainlink install`, which downloads the pinned file and checks it, then run the command again. |
| `version-exists` | `publish`: the registry already has this version of the package. | Raise `Version` under `[Package]` in `chain.toml`, then publish again. |
| `upload-failed` | `assets`: at least one file could not be uploaded. The result on stdout lists them under `failed`, each with its `error` and, when it has one, its `code`. | Fix what each failed entry reports and run `chainlink assets` again; files that did upload are not sent twice. |
