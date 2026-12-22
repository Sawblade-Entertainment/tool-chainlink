# Bootstrapper

The bootstrapper is the entry point for both Client and Server environments in the Luau flavor. It automatically discovers and manages the lifecycle of `ModuleScript` children, allowing you to organize your game logic into modular "Services" (server-side) and "Controllers" (client-side).

## Core Lifecycle

Every module loaded by the bootstrapper can implement a set of lifecycle methods. The bootstrapper calls these methods in a specific order and context.

### Common Lifecycle (Client & Server)

| Method | Timing | Description |
| :--- | :--- | :--- |
| `:init()` | **Synchronous** | Called once on every module before any `:start()` calls. If `:init()` errors, the module is excluded from all subsequent lifecycle events. |
| `:start()` | **Asynchronous** | Called once after every module has successfully completed `:init()`. Each module's `:start()` runs in its own thread. |
| `:step(time, dt)` | **Per-Frame** | Called every `RunService.Stepped` (before physics). |
| `:beat(dt)` | **Per-Frame** | Called every `RunService.Heartbeat` (after physics). |

### Client-Only Lifecycle

| Method | Timing | Description |
| :--- | :--- | :--- |
| `:draw(dt)` | **Per-Frame** | Called every `RunService.RenderStepped` (before each frame renders). |
| `:input(input, gameProcessed, phase)` | **Event-Driven** | Called on `UserInputService.InputBegan`, `InputEnded` and `InputChanged`. `phase` is `"began"`, `"ended"` or `"changed"`. |

### Server-Only Lifecycle

| Method | Timing | Description |
| :--- | :--- | :--- |
| `:playerAdded(player)` | **Event-Driven** | Called when a player joins, including players already present when the bootstrapper starts. |
| `:playerRemoving(player)` | **Event-Driven** | Called when a player leaves the game. |
| `:characterAdded(player, character)` | **Event-Driven** | Called when a player's character spawns. |
| `:characterRemoving(player, character)` | **Event-Driven** | Called when a player's character is removed. |
| `:close()` | **Shutdown** | Called during `game:BindToClose`. Used for saving data or cleanup. The server will wait for these to complete (up to 25s). |

## Dev Hooks (Studio Only)

Two more hooks exist for play tests. The bootstrapper runs them only when `RunService:IsStudio()` is true, so a live server or client has neither.

| Hook | Side | Description |
| :--- | :--- | :--- |
| `:devStart(preset)` | both | Called on every module after all `:init()` calls and before any `:start()`, when `ReplicatedStorage` has a `ChainLinkDevStart` attribute. The attribute is a string of JSON holding an object; `preset` is that object, decoded. |
| `dev` | both | A table of functions: commands for whoever drives the play test. They are called by name through a `BindableFunction` named `ChainLinkDev`. |

### Starting a play test part-way in

Set the attribute in edit mode, before starting the play test, and let the modules that own the state read it:

```luau
-- Command bar or Studio MCP, in edit mode
game.ReplicatedStorage:SetAttribute("ChainLinkDevStart", '{"stage": 3, "skipIntro": true}')
```

```luau
-- server/ProgressService.luau
function mod:devStart(preset: { stage: number? })
    if preset.stage then
        mod.startStage = preset.stage
    end
end
```

```luau
-- client/IntroController.luau
function mod:devStart(preset: { skipIntro: boolean? })
    mod.skipIntro = preset.skipIntro == true
end
```

The server and every client read the same attribute. The bootstrapper prints the preset it used, so a play test that starts part-way in says so in the Output. Clear the attribute when you are done (`SetAttribute("ChainLinkDevStart", nil)`): it is saved with the place like any other attribute. A value that is not a JSON object is ignored with a warning.

### Commands during a play test

```luau
-- server/StageService.luau
mod.dev = {
    warp = function(stage: number)
        mod.load(stage)
    end,
    state = function()
        return { stage = mod.current, bossHealth = mod.bossHealth }
    end,
}
```

```luau
-- Command bar or Studio MCP, during the play test (server)
local dev = game.ServerStorage:WaitForChild("ChainLinkDev")
print(dev:Invoke())                      -- {"StageService.state", "StageService.warp"}
dev:Invoke("StageService.warp", 3)
print(dev:Invoke("StageService.state"))  -- what the function returned
```

A command is named `<module>.<function>`, takes the arguments passed to `Invoke` after its name and returns what the function returns. `Invoke()` with no arguments lists the commands. The `BindableFunction` is made after `:init()`, and only when at least one module has a `dev` table:

| Side | Where |
| :--- | :--- |
| Server | `ServerStorage.ChainLinkDev`, which is never replicated to clients |
| Client | `ReplicatedStorage.ChainLinkDev`, made on that client and visible only to it |

The functions in `dev` ship with the game like the rest of the module, but nothing calls them outside Studio. Client code is in the player's hands either way, so a client `dev` function must not be able to do anything the client couldn't already do.

## Module Priority

Modules can define a numeric `priority` field to control the order in which `:init()` is called.

- **Lower numbers run first** (Default is `0`).
- If priorities are equal, modules are loaded alphabetically by name.

## Examples

### Example Controller (Client)

```luau
-- client/PlayerController.luau

-- set attributes here
mod.priority = 1 -- If you wish to specify run order

function mod:init()
    print("PlayerController initializing...")
end

function mod:start()
    print("PlayerController started!")
end

function mod:input(input: InputObject, gameProcessed: boolean, phase: string)
    if input.KeyCode == Enum.KeyCode.E and phase == "began" and not gameProcessed then
        print("Interact key pressed!")
    end
end
```

### Example Service (Server)

```luau
-- server/DataService.luau

-- set attributes here

function mod:init()
    -- Setup database connections etc.
    print("DataService initializing...")
end

function mod:playerAdded(player: Player)
    print(`Loading data for {player.Name}...`)
    -- Yielding is fine here; the bootstrapper spawns this in a thread
end

function mod:playerRemoving(player: Player)
    print(`Saving data for {player.Name}...`)
end

function mod:close()
    print("Shutting down DataService...")
end
```
