---
name: chnlk-input
description: Player input for Roblox games built with ChainLink — keyboard/mouse, gamepad, touch and VR mapped to game actions in one client InputController, using razorinput (vibeonline/razorinput) and ChainLink's mod:input hook. Use when the user adds or changes controls, keybinds or rebinding, mobile thumbsticks/buttons/gestures, gamepad or controller support, mouse lock or a custom camera, rumble/haptics, button prompts or glyphs that follow the device, or sends player input to the server; whenever chain.toml lists razorinput; and when input misbehaves ("typing in chat makes me move", keys stuck after alt-tab, touch buttons dead, a trigger fires many times). Also covers Roblox's Input Action System, UserInputService and ContextActionService for projects without razorinput.
---

# Player input

Input is where a game feels responsive or broken: an action that fires while the player types in chat, a key stuck down after alt-tab, a touch button the thumb can't reach, a trigger that fires a remote forty times. Turn hardware input into game actions on the client, in one place, and send the server only intent.

This describes razorinput 0.1.7 (source `Sawblade-Entertainment/pkg-razor-input`, docs https://sawblade-entertainment.github.io/pkg-razor-input/). If `chain.toml` pins another version, read its source in `~/.chainlink/packages/vibeonline_razorinput/<version>/src/` before relying on details here. Full API, defaults, a prompt helper and client/server intent code: `references/razorinput.md`. Engine APIs (Input Action System, UserInputService, ContextActionService, default bindings, mouse lock, glyphs): `references/roblox-input.md`.

Related: `chnlk-ui-design` decides where touch controls go and how prompts look; `chnlk-vide` builds the UI; `chnlk-blink`, `chnlk-performance` (rates) and `chnlk-security` (validation) cover sending input to the server; `chnlk-testing` drives play tests; `chnlk-data` saves rebinds and settings; text players type for others to see needs server filtering (`chnlk-moderation`). Studio MCP skills: `rbx-device-simulator-lua` (touch layouts on simulated devices), `rbx-network-simulator` (input delay under latency), `rbx-docs-search` (check an engine API before using it).

## 1. Pick the layer

| Situation | Use |
|---|---|
| `razorinput` in `chain.toml` `[Packages]` | razorinput for every game action, fed by one `InputController` (section 2) |
| No razorinput, new cross-device controls | Ask whether to add it (`chainlink add vibeonline/razorinput@0.1.7 --package`); otherwise Roblox's Input Action System (section 9) |
| A raw one-off (debug key, reading `InputObject.Delta`) | `mod:input` in that controller, with the `gameProcessed` rule from section 2 |
| Existing `ContextActionService:BindAction` code | Leave working code alone but write no new binds with it: Roblox lists `BindAction` as planned for deprecation |

`mod:input(input, gameProcessed, phase)` is the client bootstrapper forwarding `UserInputService.InputBegan`/`InputEnded`/`InputChanged` (phase `"began"`, `"ended"`, `"changed"`) to every client module that defines it, in priority order, each call in a `pcall`. It is raw input: one `InputObject`, no bindings. razorinput adds what games need on top: one action bound across devices, axes, layouts players can switch, touch controls and gestures, mouse look, device detection and haptics.

## 2. One InputController

razorinput is one shared module (every `use "razorinput"` returns the same table), and `RazorInput:input()` must see each `InputObject` exactly once. Give that job to one controller; every other controller only binds actions on razorinput. If two modules forward input, toggles flip twice and every action fires twice.

```lua
-- client/InputController.luau
-- The only module that feeds razorinput. Other controllers bind their own actions on it.
local UserInputService = use "UserInputService"
local RazorInput = use "razorinput"

mod.priority = -50 -- dispatch input before gameplay controllers see it

-- Keyboard keys and gamepad buttons/sticks; not mouse, touch or focus events.
local function isKeyOrPad(input: InputObject): boolean
    local inputType = input.UserInputType
    return inputType == Enum.UserInputType.Keyboard or string.sub(inputType.Name, 1, 7) == "Gamepad"
end

function mod:init()
    -- Alt-tab, or a phone sent to the background, may never report the release
    -- of a held key or finger.
    UserInputService.WindowFocusReleased:Connect(function()
        RazorInput.Touch.releaseAll()
        RazorInput:setLayout(RazorInput:currentLayout()) -- re-applying releases held keys of named binds
    end)
end

function mod:input(input: InputObject, gameProcessed: boolean, phase: string)
    -- razorinput checks gameProcessed itself for touches and mouse buttons, but
    -- not for keys or gamepad buttons: without this, typing "w" in chat walks
    -- forward. Releases always pass, so a key held before chat opened lets go.
    if gameProcessed and phase ~= "ended" and isKeyOrPad(input) then
        return
    end
    RazorInput:input(input, gameProcessed)
end
```

Why each part matters:

- **All three phases.** Sticks, triggers, mouse movement and touch drags arrive on `"changed"`; without it touch controls and mouse look stay dead.
- **Pass `gameProcessed` through and never drop touches before razorinput.** Its touch controls are `GuiButton`s, so their own touches arrive with `gameProcessed = true`; razorinput uses the flag only to keep taps on *other* UI away from gestures and mouse binds. That's why the filter drops only keyboard and gamepad presses.
- `gameProcessed` is true when the input went to a focused `TextBox` (chat included), to UI that sinks it, to gamepad menu navigation (`GuiService.SelectedObject` set) or to Roblox's own UI.
- **Key and mouse actions run synchronously inside `RazorInput:input`**, inside the bootstrapper's dispatch loop: never yield in them; `task.spawn` slow work. Touch-control actions and razorinput signals already run in their own thread.
- Gameplay controllers also clear their own held state on focus loss, respawn and whenever the controls change (entering a vehicle, opening a menu).

## 3. Binding actions

Bind game actions, not keys: one name, one handler, a key for every device.

```lua
-- client/CombatController.luau
local RazorInput = use "razorinput"

local STICK_DEADZONE = 0.2
local firing = false

local function onFire(pressed: boolean, _value: Vector3)
    if pressed == firing then
        return -- analog keys (triggers, sticks) report `true` again on every change
    end
    firing = pressed
    -- start or stop firing
end

local function onMove(active: boolean, direction: Vector3)
    -- Gamepad sticks arrive raw (no deadzone); keys give -1, 0 or 1 per axis.
    local move = Vector2.new(direction.X, direction.Y) -- x right, y up
    if not active or move.Magnitude < STICK_DEADZONE then
        move = Vector2.zero
    end
    -- use move
end

function mod:start()
    -- Touch controls parent to PlayerGui; make them in start, not init.
    local Touch = RazorInput.Touch
    RazorInput:bindAction("Fire", onFire, "MouseButton1", "ButtonR2", Touch.button({ name = "Fire", text = "Fire" }))
    RazorInput:bindAxis("Move", onMove, RazorInput.createAxis("W", "S", "A", "D"), "Thumbstick1")
end
```

- Keys are `Enum.KeyCode` names (`"Space"`, `"ButtonA"`, `"DPadUp"`), mouse names (`"MouseButton1"`, `"MouseWheelUp"`...) or VR names (section 7). A bad name only warns ("is not a valid KeyCode or mouse input name") and is skipped: read the output after binding. Values per source (trigger pull in `Z`, stick in `X`/`Y`, wheel taps) are tabled in the reference.
- An axis handler's `pressed` is the state of the key that just changed, not of the axis: read the vector. A stick release can carry its last position, so treat `pressed == false` as zero, as above.
- **One key drives one bind**: the last bind to claim a key wins, silently. Give each key one owner. For modes (on foot, driving, in a menu), bind the mode's actions when it starts and `unbind(name)` them when it ends, or keep one bind whose handler checks the mode.
- Always name binds: only named binds can be unbound, follow layouts and show in prompts.
- **Rebinding is layouts**: `getLayout()` returns the active scheme filled in from `"Default"`; set `layout.keys.Fire = { "F", "ButtonX" }`, then `createLayout("Custom", layout)` and `setLayout("Custom")`. Save the key strings in the player's settings data (`chnlk-data`) and rebuild the layout on join.

**Keys Roblox already uses.** razorinput only listens; it never stops Roblox's own controls. Space still jumps, LeftShift still toggles shift lock, 1-9 still equip tools. Pick other keys or turn the feature off (`StarterPlayer.EnableMouseLockOption`, `StarterGui:SetCoreGuiEnabled(Enum.CoreGuiType.Backpack, false)`, `Touch.setDefaultControlsEnabled(false)`). Esc, F9, F11, F12, PrintScreen and gamepad Start are reserved. To take keys from the default character controls, see "Sinking default controls" in `references/roblox-input.md`.

## 4. Mobile controls

`RazorInput.Touch` builds on-screen controls that feed the same binds as keys. Keep Roblox's thumbstick and jump button when the player walks a normal character; replace them (`Touch.setDefaultControlsEnabled(false)` plus your own `Touch.thumbstick`) when movement is custom: vehicles, fighters, top-down.

- Controls: `Touch.thumbstick` (fixed, or `dynamic = true` to appear under the thumb; deadzoned, y up), `Touch.button` (held while touched), `Touch.toggle` (flips per touch), `Touch.touchpad` (invisible drag area for a camera). `Touch.gestures()` gives `tap`, `doubleTap`, `longPress`, `swipe`, `pan`, `pinch` and `rotate` signals. Pass controls to `bindAction`/`bindAxis` like keys.
- They show while the last input was touch and hide in VR; hiding releases what was held. A new touch goes to buttons, then sticks, then touchpads, and the owner keeps it until the finger lifts; touches no control takes, and that didn't land on other UI, go to gestures. Controls sink input, so the default camera doesn't turn under a thumb.
- **Placement belongs to `chnlk-ui-design`** (thumb reach, ≥ 56 px for frequent actions, clear of Roblox's thumbstick and jump button and the safe areas). Give every control a unique `name` and place them with a layout recomputed when `Camera.ViewportSize` changes: `RazorInput:createLayout("Touch", { touch = { Fire = { position = UDim2.new(1, -120, 1, -190), size = 80 } } })`, then `setLayout("Touch")`. Sizes are pixels for buttons and sticks, `UDim2` for touchpads.
- To draw controls inside your own Vide view, pass `parent = frame`; razorinput still routes the touches. Custom art takes `asset "ui/..."` ids.
- A control hidden mid-press (menu opens, view unmounts) may never see its finger lift: call `Touch.releaseAll()` when you hide one.
- Check the layout on a small phone, a notched phone and a tablet with the Studio MCP's `rbx-device-simulator-lua` skill.

## 5. Camera and mouse lock

For a custom camera, give mouse and touch the same delta handler:

```lua
-- in a CameraController, with `local RazorInput = use "razorinput"` at the top
local look = Vector2.zero -- screen-space delta since the last frame, y down

local function onLook(delta: Vector2, _position: Vector2, _active: boolean)
    look += delta
end

function mod:start()
    RazorInput.mouseLook({ sensitivity = 0.3 }).moved:connect(onLook)
    RazorInput.Touch.touchpad({ name = "Look", sensitivity = 0.4 }).moved:connect(onLook)
end

function mod:draw(dt: number)
    -- apply `look` to the camera, then reset it; add a gamepad stick here as a rate (below)
    look = Vector2.zero
end
```

- **A gamepad stick is a rate, not a delta.** Keep `Thumbstick2`'s latest value from a bind and turn by `value * speed * dt` each frame; fed into the delta handler, look speed would depend on how often the stick reports.
- `mouseLook({ button = "MouseButton2" })` reports only while right-drag is held; without `button` it reports all movement (first person, locked cursor).
- **Locking the cursor is up to you**: `UserInputService.MouseBehavior = Enum.MouseBehavior.LockCenter`. Roblox's default camera also writes `MouseBehavior` (right-drag, shift lock, first person), so set yours every frame after it with `RunService:BindToRenderStep("MouseLock", Enum.RenderPriority.Camera.Value + 1, fn)`, or own the camera (`CameraType = Scriptable`), and confirm in a play test. Turn shift lock off too, or the player's toggle fights yours.
- Free the cursor in menus with a visible `GuiButton` that has `Modal = true`: it overrides `MouseBehavior` while shown.

## 6. Prompts that follow the device

- `RazorInput:device()` is `"KeyboardMouse"`, `"Touch"`, `"Gamepad"` or `"VR"`, and `RazorInput.deviceChanged:connect(fn)` fires on change. It follows the last input collapsed to four devices, so mouse and keyboard don't thrash, but one tap on a tablet with a gamepad flips it to `"Touch"`.
- `UserInputService.PreferredInput` (`KeyboardAndMouse`, `Gamepad`, `Touch`, `MicroGamepad`; watch with `GetPropertyChangedSignal`) is Roblox's steadier guess at the primary device: a phone with a Bluetooth keyboard stays `KeyboardAndMouse` when tapped. Use it for layout choices (which HUD, whether to show touch buttons) and razorinput's device for "press X" prompts. `TouchEnabled` is not "is mobile": touch-screen laptops have it.
- Key text comes from `UserInputService:GetStringForKeyCode(keyCode)`, which follows the keyboard layout (`KeyCode.W` reads "Z" on AZERTY): never show key names raw. Gamepad glyphs come from `GetImageForKeyCode(keyCode)`. Mouse buttons need your own labels.
- Read keys from the active layout, not hard-coded strings, so rebinding updates prompts, and refresh on `deviceChanged` and `layoutChanged` (helper and Vide sources in the reference).
- `ProximityPrompt`s draw their own glyphs; set `KeyboardKeyCode`/`GamepadKeyCode` to match your binds.

## 7. Haptics and VR

`RazorInput.Haptics` vibrates phones, gamepads and VR controllers through `HapticEffect` (Roblox's replacement for `HapticService`); keyboard and mouse do nothing.

- `Haptics.pulse(strength?, duration?, side?)`: 0-1, seconds, `"Left"`/`"Right"`/`"Both"`. A newer pulse replaces the last on that side, so `pulse(value.Z, 10)` on every trigger change gives a rumble that follows the trigger; `Haptics.stop()` on release.
- `Haptics.play(preset, side?)` (`"UIClick"`, `"UIHover"`, `"UINotification"`, `"GameplayExplosion"`, `"GameplayCollision"`) and `Haptics.waveform(keys, side?)` for a custom curve.
- Rumble for what the player did or felt (a hit, a landing), short and rare: constant buzz is noise and drains phones. Offer an off switch in settings (`Haptics.setEnabled(false)`).

VR controllers report as `Gamepad1` and bind by name: `VRLeftTrigger`/`VRRightTrigger` (pull in `Z`), `VRLeftGrip`/`VRRightGrip`, `VRLeftStick`/`VRRightStick`, `VRButtonA`/`B`/`X`/`Y`. They alias gamepad keys, so a pad's matching button fires them too. `RazorInput.VR` gives hand and head poses, pointer rays and recentering (reference). Touch controls hide and `device()` is `"VR"` while a headset is in use.

## 8. Sending input to the server

Most input never reaches the server: Roblox replicates character movement from the default controls, and camera, UI and effects stay on the client. Send only what the server must decide, as intent (`chnlk-security`): "use ability 2 aimed here", never "deal 30 damage".

| Input | Send |
|---|---|
| A press: fire, ability, interact, jump in a custom controller | Reliable event on the press edge, carrying what the server can't know (slot, aim direction) |
| Held or analog state the server simulates (vehicle throttle, custom movement) | Unreliable event at 10-20 Hz (`chnlk-performance`), when changed, plus a slow resend |
| Aim direction other players must see | Unreliable at 10-20 Hz, quantised |

```blink
-- connection/Input.blink
option Casing = Camel
option RemoteScope = "INPUT"
option ServerOutput = "../server/connection/Input.luau"
option ClientOutput = "../client/connection/Input.luau"

event moveIntent {
    From: Client, Type: Unreliable, Call: SingleSync,
    Data: struct { seq: u16, move: f16[2] },
}

event useAbility {
    From: Client, Type: Reliable, Call: SingleAsync,
    Data: struct { slot: u8(1..4), aim: vector },
}
```

The sending controller and the validating service are in `references/razorinput.md` ("Sending intent"). The rules behind them:

- **Send from a tick, not the input callback.** `mod:beat` at most every 1/20 s, and only when the deadzoned, quantised value changed; raw stick noise otherwise sends every frame.
- **Unreliable packets drop and reorder.** Number them (`seq`, wrapping at 65536) so the server ignores late ones, resend the current state about every 0.5 s, and have the server treat input older than ~1 s as zero. Otherwise one lost "stopped" packet, or a player who alt-tabs, leaves the vehicle driving.
- **Latch short presses.** If presses are sampled on a tick, OR them into a pressed-since-last-send mask cleared after sending, so a tap shorter than one tick still counts.
- **Validate as hostile** (`chnlk-security`): rate limit per player, reject NaN and inf (`x ~= x` first: NaN fails every comparison), clamp vectors to length 1 (diagonal keys give 1.41), and check cooldowns and ownership on the server for every press.

## 9. Without razorinput

- **Input Action System**, Roblox's recommended layer: an `InputContext` (`Enabled`, `Priority`, `Sink`) holds `InputAction`s (`Type` `Bool`, `Direction1D`/`2D`/`3D` or `ViewportPosition`), each with one `InputBinding` per device (`KeyCode`, composite `Up`/`Down`/`Left`/`Right`, or `UIButton` for an on-screen button). Connect `Pressed`/`Released`/`StateChanged`, and poll `GetState()` each frame for held analog values, since `StateChanged` fires once per change. Studio's Input Action Manager saves these in the place file, which ChainLink doesn't sync to the repo: create them from the InputController with `new`, or keep them as `.rbxmx` under `shared/`.
- **Raw `mod:input`**: the `gameProcessed` rule from section 2 (drop presses, keep releases).

## Testing

- `chainlink check` the changed files, then play test in the open Studio (`chnlk`, "Checking a change in Studio").
- Drive keys and the mouse with the Studio MCP's `user_keyboard_input`/`user_mouse_input` tools in a play test (`chnlk-testing`). Type in chat: no action should fire. Alt-tab with a key held: nothing should stay held.
- Gamepad: Studio's Controller Emulator. Touch layouts: `rbx-device-simulator-lua`. Responsiveness under latency: `rbx-network-simulator`. Unit tests can feed mock `InputObject`s to `RazorInput:input(mock, gameProcessed)`, as razorinput's own tests do.

## Review checklist

1. Exactly one module calls `RazorInput:input`, from `mod:input`, for all three phases, passing `gameProcessed`?
2. Keyboard and gamepad presses dropped when `gameProcessed`, releases always forwarded, touches never filtered before razorinput?
3. Every game action bound for keyboard/mouse, gamepad and touch (or deliberately not, like PC-only debug keys)?
4. Triggers and sticks edge-checked where an action must fire once; sticks deadzoned and zeroed on release; axis handlers read the vector?
5. Held state released on focus loss, respawn, mode changes and hidden touch controls (`Touch.releaseAll`)?
6. Each key owned by one bind, none fighting a Roblox default (Space, Shift, 1-9) unless that default is off?
7. No yielding inside key or mouse actions?
8. Touch controls placed per `chnlk-ui-design` and checked on a small phone; Roblox's default controls kept or replaced on purpose?
9. Prompts read from the active layout with `GetStringForKeyCode`/`GetImageForKeyCode`, refreshed on `deviceChanged` and `layoutChanged`?
10. Only intent goes to the server: presses reliable on the edge, continuous input unreliable at 10-20 Hz with `seq`, resend and a server timeout; every handler rate limited and validated?
11. Haptics short, tied to events, with a settings toggle?
12. No new `ContextActionService:BindAction` code?
