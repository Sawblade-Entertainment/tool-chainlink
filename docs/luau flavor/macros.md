# Macros

The build system provides a set of global "macros" (injected helper functions) that are prepended to Luau scripts when the source assigns from them (`x = use ...`, `part.Texture = asset ...`). A bare call whose result is not assigned does not inject the macro.

## Line numbers

Injected macros, and the `local mod = {}` that wraps Services and Controllers, go on the script's first line, ahead of your own first line, so they never push your code down. The only lines added above your code are the `--!strict`, `--!native` and `--!optimize 2` header. An error at line N in Studio's Output is therefore line N - 3 of your file.

The header is skipped when a file already starts with `--!strict` and nothing is injected into it (it uses no macro and is not a wrapped Service or Controller). Its line numbers match the file exactly.

Because the macros themselves are on that first line, an error raised inside one (a module that fails to load through `use`, or an "Infinite yield possible" warning from its `WaitForChild`) is reported at line 4 in a frame named `use`, `new` or `asset`. That frame is the macro, not line 1 of your file: the next frame in the stack trace is the line that called it.

`chainlink expand` does this arithmetic and shows the result:

```bash
chainlink expand server/DataService.luau             # the script as Studio has it
chainlink expand server/DataService.luau --line 12   # prints server/DataService.luau:9
```

Without `--line` it prints the script exactly as `serve` and `build` send it, so you can see the header, which helpers were injected and the `mod` wrapper. With `--line N` it prints `file:line` for line N of an error or stack frame in Studio, or says that the line is injected: one of the header lines, or the `return mod` after the last line of a Service or Controller. For line 4 it prints your file's line 1 and notes the injected code that shares the line. `--json` gives the same as `source`, `offset`, `macros`, `wrapped` and `line`. See [Expanding a script](../usage/index.md#expanding-a-script).

## Installed packages

Macros are for your project's own scripts. `serve` and `build` send a script of an installed package to Studio exactly as it is on disk: no header, no macro helpers and no `mod` wrapper, so its line numbers are the file's own and `use`, `new` and `asset` are not defined inside it. See [Inside a package](packages.md#inside-a-package).

## Injected Globals

### `use "module"`
A versatile utility for loading modules or retrieving services.

**Behavior:**
- If `module` is a string:
    - If it starts with `.` or `@`, it is passed directly to `require(module)`.
    - If it starts with `/`, it is a path under `ReplicatedStorage`: each segment is found with `WaitForChild` and the result is required.
    - If it is lowercase, it is treated as a package name and resolved via `game.ReplicatedStorage.packages[module]`.
    - Otherwise, it is treated as a Roblox Service name and resolved via `game:GetService(module)`.
- Otherwise, `module` is passed directly to `require(module)`.

**Example:**
```lua
local TweenService = use "TweenService" -- Retrieves game:GetService("TweenService")
local MyPackage = use "my_package"      -- Retrieves require(game.ReplicatedStorage.packages.my_package)
local Config = use "/shared/Config"     -- Retrieves require(game.ReplicatedStorage.shared.Config)
local MyModule = use path.to.module     -- Retrieves require(path.to.module)
```

### `new "instance"`
A shorthand for creating new Roblox instances.

**Behavior:**
- Calls `Instance.new(instance)` and returns the result.

**Example:**
```lua
local part = new "Part" -- Equivalent to Instance.new("Part")
```

### `asset "path"`
Returns the content ID of a file in the project's `assets/` directory that `chainlink assets` has uploaded.

**Behavior:**
- `path` is the file's path under `assets/`, with forward slashes and its extension.
- Looks the path up in `ReplicatedStorage.assets`, a ModuleScript that `serve` and `build` generate from `assets.lock.json`.
- Errors if the file has not been uploaded yet.

**Example:**
```lua
local icon = asset "ui/icon.png" -- "rbxassetid://123456789"
sound.SoundId = asset "sfx/hit.ogg"
```

## What a macro can't do

- **Be called in a script that never assigns from it.** The helper for a macro is injected into a script only when its text has `= use`, `= new` or `= asset` (spaces or a line break may follow the `=`). `print(new "Part")`, `return use "Players"` and `local a, b = 1, new "Part"`, where the macro is not the first thing after the `=`, don't count. If no other line of the script assigns from that macro, the call fails in Studio with "attempt to call a nil value". `chainlink check` does not report it, because it knows the macros as globals. `chainlink expand <file>` shows which helpers a script got.
- **Assign to a bare global and pass the strict check.** `Players = use "Players"` gets the helper and runs, but `chainlink check` reports `Unknown global 'Players'`. Assign to a `local`.
- **Load a package whose name has a capital letter.** `use` takes an all-lowercase name as a package in `ReplicatedStorage.packages` and any other plain name as a service, so `use "MyPackage"` calls `game:GetService("MyPackage")`.
- **Fail when a package or path isn't there.** `use "razorinput"` and `use "/shared/Config"` find each part with `WaitForChild` and no timeout, so a missing package or a wrong path never raises an error: the script stops at that line and Studio warns "Infinite yield possible". `asset` waits for `ReplicatedStorage.assets` the same way in a project that has no `assets.lock.json` yet.
- **Reach outside `ReplicatedStorage` by path.** `use "/a/b"` starts at `ReplicatedStorage`. For a module anywhere else, pass the instance (`use(script.Parent.Config)`) or a relative path (`use "./Config"`).
- **Give `chainlink check` a type through a computed argument.** `check` knows what `use "..."` and `new "..."` return only when the argument is a plain string, or for `use` an instance such as `script.Parent.X`. With a variable or a built string (`use(name)`, `use("/shared/" .. name)`) the result is `any`, and `new(className)` is a plain `Instance`.
- **Set a parent or properties with `new`.** `new` takes the class name and nothing else. `new("Part", workspace)` is an argument-count error in `chainlink check`.
- **Run anywhere but a synced script.** `serve` and `build` add the helpers to the `.luau` and `.lua` files in the synced folders, and to nothing else:
    - a helper script run by Lune (`lune run tools/gen.luau`), and any module it requires: `use` is nil there;
    - a script inside a model file (`.rbxm` or `.rbxmx`), which is sent as it is;
    - `src/` built as a model (`chainlink build lib.rbxm`) or published as a package, which is copied as it is;
    - the Studio command bar, and scripts written in Studio.
