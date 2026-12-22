package main

// Error codes: the stable name of each kind of failure a caller branches on.
//
// With --json a failing command prints {"error", "usage", "code"} on stderr.
// The message is English and may be reworded; the code is the interface. A
// code is unique and is never renamed or given another meaning, so a script,
// an agent or the VS Code extension can tell "serve isn't running" from "no
// plugin connected" without matching text. `check` and `status`, which exit 1
// with their result on stdout, carry the code in that result.
//
// Every code is declared once, below, with what it means and what the caller
// should do about it. `chainlink help --json` lists them (error_codes) and so
// does docs/usage/errors.md, which TestErrorCodesPage keeps equal to these
// declarations.
//
// Not every error has a code. Give one to a failure a caller would act on
// differently, at the place where the kind of failure is known:
//
//	return codedf(codeNotFound, "github API returned status: %s", resp.Status)
//	return withCode(codeNetworkError, err)
//
// Callers go on wrapping with %w as usual: errorCodeOf finds the code through
// the wrapping (errors.As), and the outermost code wins.

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"syscall"
)

// errorCode is the stable name of one kind of failure, in kebab-case.
type errorCode string

// codeInfo documents one code: an entry of error_codes in `help --json` and a
// row of docs/usage/errors.md.
type codeInfo struct {
	Code    errorCode `json:"code"`
	Meaning string    `json:"meaning"`
	Action  string    `json:"action"` // what the caller should do about it
}

// errorCodes is every declared code, in the order declared.
var errorCodes []codeInfo

// declareCode declares a code with its one-line meaning and what the caller
// should do. Declare codes only in the block below.
func declareCode(code, meaning, action string) errorCode {
	errorCodes = append(errorCodes, codeInfo{Code: errorCode(code), Meaning: meaning, Action: action})
	return errorCode(code)
}

// The codes. Add new ones; never rename one or change what it means.
var (
	// Calling a command (exit 2).
	codeUsage = declareCode("usage",
		"The command was called with a flag or argument it doesn't take, or without one it needs (exit 2).",
		"Fix the call from the `usage` line of the error, or read `chainlink <command> -h --json`.")
	codeUnknownCommand = declareCode("unknown-command",
		"There is no command by that name (exit 2).",
		"Use one of the commands the message lists; `chainlink help --json` describes them.")
	codeConfirmationRequired = declareCode("confirmation-required",
		"`install` has something to download and can't ask first: it never prompts with `--json` or without a terminal (exit 2).",
		"Run `chainlink install --dry-run --json` to see the downloads, then `chainlink install -y`.")

	// The project.
	codeNotAProject = declareCode("not-a-project",
		"The working directory has no `chain.toml`, so it is not a ChainLink project.",
		"Run the command in the project folder, or make the folder a project with `chainlink init`.")
	codeAlreadyAProject = declareCode("already-a-project",
		"`init`: the folder already has a `chain.toml`.",
		"Nothing to create: the project exists. Change it with `chainlink add` and `chainlink install`.")
	codeInvalidChainToml = declareCode("invalid-chain-toml",
		"`chain.toml` is there but could not be read as TOML, or a table in it has the wrong shape.",
		"Fix `chain.toml` at the place the message names.")
	codeInvalidSpec = declareCode("invalid-spec",
		"A tool or package spec is not written as `owner/repo@tag` or `scope/name@version`.",
		"Correct the spec, in the command or in `chain.toml`.")
	codeMissingSetting = declareCode("missing-setting",
		"A value the command needs is not set in `chain.toml`: `PlaceId`, `UserId` or `GroupId` under `[Roblox]`, or `Name` and `Version` under `[Package]`.",
		"Add the setting the message names to `chain.toml`, or pass the flag it names (such as `--place`).")

	// serve and status.
	codeServeNotRunning = declareCode("serve-not-running",
		"No `chainlink serve` answers on the port (chainlink.json's, 8013, or the one passed with `-p`).",
		"Start `chainlink serve` in the project folder and leave it running (`serve --json` prints one line once it listens), or pass its port with `-p`.")
	codeServeTokenRejected = declareCode("serve-token-rejected",
		"A `chainlink serve` answers on the port but rejects the token in this folder's `chainlink.json`; it is probably another project's serve.",
		"Run the command in the folder that serve was started in, or pass this project's port with `-p`.")
	codeServeOutdated = declareCode("serve-outdated",
		"The `chainlink serve` on the port is from an older ChainLink that can't report its status.",
		"Stop it and start `chainlink serve` again with the current `chainlink`.")
	codePortInUse = declareCode("port-in-use",
		"`serve` or `ui` could not listen because the port is taken, usually by a `chainlink serve` that is already running.",
		"Use the serve that is running (`chainlink status` reports on it), stop it, or pick another port with `-p`.")
	codePluginNotConnected = declareCode("plugin-not-connected",
		"`status` result: serve is running but no Studio plugin is connected to it.",
		"Ask the user to open the place in Studio and press Connect in the ChainLink plugin, then run `chainlink status --wait`.")
	codePlaceLocked = declareCode("place-locked",
		"`status` result: no plugin is connected because another Studio holds the place's ChainLink lock; `lockedBy` of that entry in `clients` names its user.",
		"Tell the user who holds the lock. Once that Studio disconnects (or 30 seconds after it closes) the user can press Connect; then run `chainlink status --wait`.")
	codeSyncFailed = declareCode("sync-failed",
		"`status` result: a connected plugin could not apply a change; `error` of that entry in `clients` says why.",
		"Fix the cause, then ask the user to Disconnect and Connect in the ChainLink plugin, which syncs everything again.")
	codeSyncPending = declareCode("sync-pending",
		"`status` result: a plugin is connected but Studio does not have every change yet, or serve is still reading changes.",
		"Run `chainlink status --wait`; if it was waiting already, raise `--timeout`.")

	// check, and the tools it runs.
	codeCheckFailed = declareCode("check-failed",
		"`check` result: luau-lsp or selene reported at least one error; `diagnostics` lists them.",
		"Fix each diagnostic whose `severity` is `error`, then run `chainlink check` again.")
	codeToolMissing = declareCode("tool-missing",
		"A tool the command runs (luau-lsp, selene, lune or another from `chain.toml`) has no usable install: its folder holds no executable, or installing it failed for a reason that has no code of its own.",
		"Read the message. If the install is broken, delete the tool's folder under `~/.chainlink/tools` and run the command again to reinstall it.")

	// audio.
	codeAudioCheckFailed = declareCode("audio-check-failed",
		"`audio check` result: at least one sound ID would not load; `sounds` lists every ID with its `status`, and a `problem` for the ones that are not `ok`.",
		"Replace each ID whose `status` is `empty`, `private` or `not-audio` (`chainlink audio search` finds sounds any experience may play), wait for or re-upload a `moderated` one, then run `chainlink audio check` again.")

	// Tokens and keys.
	codeRegistryTokenMissing = declareCode("registry-token-missing",
		"No token for the package registry was passed or saved.",
		"Pass `--token <token>`, or ask the user to run `chainlink login` (it may need a browser).")
	codeRegistryTokenRejected = declareCode("registry-token-rejected",
		"The package registry refused the token (HTTP 401 or 403).",
		"Ask the user to run `chainlink login` again or pass a valid `--token`, and check that the account may publish under the package's scope.")
	codeCloudKeyMissing = declareCode("cloud-key-missing",
		"No Roblox Open Cloud API key was passed, set in `ROBLOX_API_KEY` or saved.",
		"Pass `--api-key <key>`, set `ROBLOX_API_KEY`, or ask the user to run `chainlink login-cloud`.")
	codeCloudKeyRejected = declareCode("cloud-key-rejected",
		"Roblox refused the Open Cloud API key (HTTP 401 or 403): it is wrong, expired, limited to other IP addresses, or lacks a permission for this place or creator.",
		"Ask the user to check the key at create.roblox.com/dashboard/credentials (`chainlink login-cloud` lists what it needs) and to save the corrected key.")

	// The network and downloads.
	codeNetworkError = declareCode("network-error",
		"A server could not be reached: no connection, a DNS failure or a timeout.",
		"Check the connection and any proxy settings, then run the command again.")
	codeDownloadFailed = declareCode("download-failed",
		"A download was answered with an error status, or was not the file expected.",
		"Run the command again later; the message has the server's status.")
	codeRateLimited = declareCode("rate-limited",
		"GitHub refused the request (HTTP 403 or 429), usually because the hourly limit for requests without a token was reached.",
		"Set `GITHUB_TOKEN` to a GitHub token, or wait and run the command again.")
	codeNotFound = declareCode("not-found",
		"The tool release, package or version asked for does not exist on GitHub or in the package registry.",
		"Check the owner or scope, the name and the version of the spec, in `chain.toml` or the command.")
	codeNoPlatformAsset = declareCode("no-platform-asset",
		"The release exists but has no file for this operating system and CPU.",
		"Use a version of the tool that publishes a build for this platform.")
	codeVerificationFailed = declareCode("verification-failed",
		"A download is not the file it should be: its SHA-256 differs from what `chain.lock` pins, the release's `SHA256SUMS` lists, GitHub reports or this chainlink was built to expect, or the release no longer has the pinned file. Nothing was installed.",
		"Stop and tell the user; don't retry around it or remove the pin. If the file was replaced upstream on purpose, `chainlink install --repin` pins the new one.")
	codeCacheDiffersFromLock = declareCode("cache-differs-from-lock",
		"A cached tool or package was installed from a different file than `chain.lock` pins. A cached tool in that state is not run.",
		"Run `chainlink install`, which downloads the pinned file and checks it, then run the command again.")

	// Publishing and uploading.
	codeVersionExists = declareCode("version-exists",
		"`publish`: the registry already has this version of the package.",
		"Raise `Version` under `[Package]` in `chain.toml`, then publish again.")
	codeUploadFailed = declareCode("upload-failed",
		"`assets`: at least one file could not be uploaded. The result on stdout lists them under `failed`, each with its `error` and, when it has one, its `code`.",
		"Fix what each failed entry reports and run `chainlink assets` again; files that did upload are not sent twice.")
)

// codedError is an error with a code. It prints as the error it wraps, so
// giving an error a code never changes its message.
type codedError struct {
	code errorCode
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }
func (e *codedError) Unwrap() error { return e.err }

// withCode gives err a code; a nil err stays nil. An error that already has a
// code gets the new one, since the outermost code wins.
func withCode(code errorCode, err error) error {
	if err == nil {
		return nil
	}
	return &codedError{code: code, err: err}
}

// codedf is fmt.Errorf with a code.
func codedf(code errorCode, format string, a ...any) error {
	return &codedError{code: code, err: fmt.Errorf(format, a...)}
}

// withCodeIfNone gives err a code unless it carries a more specific one from
// deeper down, such as the network error that kept a tool from installing.
func withCodeIfNone(code errorCode, err error) error {
	var ce *codedError
	if err == nil || errors.As(err, &ce) {
		return err
	}
	return &codedError{code: code, err: err}
}

// errorCodeOf returns err's code, or "" if it has none. A usage error without
// a code of its own is codeUsage.
func errorCodeOf(err error) errorCode {
	var ce *codedError
	if errors.As(err, &ce) {
		return ce.code
	}
	var ue *usageError
	if errors.As(err, &ue) {
		return codeUsage
	}
	return ""
}

// chainTomlError gives a failure to read chain.toml its code: there is no
// such file, or it is there and can't be used.
func chainTomlError(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return withCode(codeNotAProject, err)
	}
	return withCode(codeInvalidChainToml, err)
}

// downloadStatusCode is the code for a download or release lookup that was
// answered with an HTTP status other than 200.
func downloadStatusCode(status int) errorCode {
	if status == http.StatusNotFound {
		return codeNotFound
	}
	return codeDownloadFailed
}

// listenError gives a failure to listen on a port its code when the port is
// taken. Windows reports that as WSAEADDRINUSE (10048), which the syscall
// package does not map to EADDRINUSE.
func listenError(err error) error {
	const wsaeaddrinuse = syscall.Errno(10048)
	var errno syscall.Errno
	if errors.As(err, &errno) && (errno == syscall.EADDRINUSE || errno == wsaeaddrinuse) {
		return withCode(codePortInUse, err)
	}
	return err
}
