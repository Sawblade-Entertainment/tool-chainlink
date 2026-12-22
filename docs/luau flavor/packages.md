# Packages

ChainLink provides a custom `use` implementation for the Luau flavor to simplify dependency management and package resolution.

## Import Syntax

All imports should be placed at the top of your script. The custom require uses a string-based pathing system:

```lua
-- Correct import format
local RazorInput = use "razorinput"
local CharacterController = use "./CharacterController"
```

## Path Resolution

The behavior of `use` depends on the prefix of the path provided:

### 1. Package Resolution (Lowercase)
If a path is all lowercase and does **not** start with `./`, `../`, `@` or `/`, `use` looks for it in `ReplicatedStorage.packages`. A name with any uppercase letter is treated as a service instead (see Best Practices).

- **Example**: `use "razorinput"` > Looks for `game.ReplicatedStorage.packages.razorinput`.
- This allows you to reference shared libraries and third-party packages without knowing their exact location in the DataModel.

### 2. ReplicatedStorage Paths
Paths starting with `/` resolve from `ReplicatedStorage`, waiting for each segment with `WaitForChild`.

- **Example**: `use "/shared/Config"` > Requires `game.ReplicatedStorage.shared.Config`.

### 3. Relative Resolution
Paths starting with `./` or `../` resolve relative to the current script's location in the hierarchy, similar to standard file system paths.

### 4. Absolute/Special Resolution
Paths starting with `@` are handled as special absolute paths (depending on project configuration).

## Inside a Package

The Luau flavor is for your project's own scripts. An installed package is plain Luau, and `chainlink serve` and `chainlink build` both copy its scripts into `ReplicatedStorage.packages` exactly as they are on disk:

- no `--!strict`, `--!native`, `--!optimize 2` header, so an error's line number is the line in the package's file;
- no [macro](macros.md) helpers, so `use`, `new` and `asset` are not defined in a package's script;
- no `local mod = {} ... return mod` wrapper, even for a file named `*Service.luau` or `*Controller.luau`.

Packages come from a Wally registry and are often someone else's code, so ChainLink does not rewrite them. `chainlink publish` uploads `src/` unchanged, and a model build (`chainlink build mylib.rbxm`) writes it unchanged too.

When you write a package, use what plain Luau has:

```lua
local Players = game:GetService("Players") -- not use "Players"
local Signal = require(script.Parent.Signal) -- not use "./Signal"
local part = Instance.new("Part") -- not new "Part"
```

While you develop a package, its `src/` is one of your own project's roots (see [Configuration](../setup/configuration.md)), so `serve` and a place build still apply the flavor to it there. A macro that works in your own place is missing for everyone who installs the package, so keep `src/` to plain Luau.

## Best Practices

- **Top-of-File**: Always place your `use` calls at the very beginning of the script to ensure dependencies are loaded before any logic executes.
- **Naming**: Use lowercase for package names in `ReplicatedStorage.packages` to maintain consistency across the project.
- **Service**: Use uppercase for service names. Acts as a shortcut to game:GetService(). use "Players" or game:GetService("Players") whichever you prefer.
