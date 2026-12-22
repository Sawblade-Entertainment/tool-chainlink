# Working on ChainLink

ChainLink is a Go CLI for Roblox development: a tool and package manager, a Roblox Studio sync server and a Luau flavor. This file is for changing ChainLink itself. To build a game with it, read [src/skills/chnlk/SKILL.md](src/skills/chnlk/SKILL.md) instead.

| Path | What is there |
|---|---|
| `src/` | The CLI: one Go package (`package main`), with its tests beside the code as `*_test.go` |
| `src/skills/<name>/SKILL.md` | Agent skills, embedded in the binary and installed by `chainlink skills` |
| `src/templates/` | Files embedded in the binary: the `AGENTS.md` section that `chainlink skills --project` writes, the Luau behind the `use`/`new`/`asset` macros and their type declarations, the plugin's model file |
| `src/plugin/` | The Roblox Studio plugin, installed by `chainlink self-install` |
| `src/bootstrap/` | The server and client scripts that require a game's modules and drive their lifecycle |
| `src/gui/` | The `chainlink ui` dashboard |
| `docs/`, `mkdocs.yml` | The documentation site (MkDocs) |
| `web/` | The download page, deployed as the site root with the docs under `/docs/` |

## Build and test

| Run | To |
|---|---|
| `make test` | Run the tests (`cd src && go test ./...`) |
| `make local` | Run the tests, build for this machine and install to `~/.chainlink/bin` |
| `make` | Run the tests, then build every platform into `bin/` |

CI (`.github/workflows/test.yml`) checks formatting, vets and tests on Linux and Windows. macOS is not in CI, so run the tests on a Mac (with `-race`) before a release. Run the same before you commit; `gofmt -l .` must print nothing:

```bash
cd src && gofmt -l . && go vet ./... && go test ./...
```

To try a build by hand, name the binary exactly `chainlink`, in a scratch folder. Run under a name that starts with `chainlink-`, it installs itself over `~/.chainlink/bin/chainlink` and the Studio plugin; under any other name it acts as a tool proxy (`classifyInvocation` in `src/main.go`). Tests reach commands through `runCLI` and need no binary.

## Rules a change must keep

The CLI's conventions are listed at the top of [src/cli.go](src/cli.go).

- Every command takes `--json`, then prints its result as one line of JSON on stdout (`emitResult`) and never prompts.
- JSON field names are an interface: add fields, never rename or remove one.
- Exit codes are 0 success, 1 failure and 2 bad usage. Their meanings never change.
- A new command goes in `commands()` and `usageCommands` in `src/main.go`, and gets a row in the CLI table of `src/skills/chnlk/SKILL.md`. Tests fail until all three agree.
- A command is documented in three places that change together: `README.md`, `docs/usage/index.md` and `src/skills/chnlk/SKILL.md`.
- A skill's folder is named `chnlk` or `chnlk-*`, and its `SKILL.md` declares the same `name:` (`TestBundledSkills`).
- A failure a caller would act on differently has an error code, declared once in `src/errcodes.go` and never renamed. A new code needs a scenario in `codeScenarios` (`src/errcodes_test.go`) and a regenerated `docs/usage/errors.md`: `go test -run TestErrorCodesPage -args -write-error-codes` in `src/`.
- Every file ChainLink downloads to unpack or run is hashed and checked first (`src/lock.go`): against `chain.lock`, a release's `SHA256SUMS` or GitHub's digest. A failed check is made with `verifyFailed` and installs nothing. `docs/trust.md` says what is trusted, so change it with the behavior.
