# razorinput 0.1.7 reference

Read from the package source (`src/init.luau`, `src/Touch/*`, `src/MouseLook.luau`,
`src/Haptics.luau`, `src/VR.luau`). For another version, read
`~/.chainlink/packages/vibeonline_razorinput/<version>/src/` instead of trusting
this file.

## Contents

- Core: binds, values, layouts, device
- Touch controls and gestures
- Mouse look
- Haptics
- VR
- Signals and threading
- Gotchas from the source
- Prompt helper
- Sending intent (client and server)

## Core

`local RazorInput = use "razorinput"`. Exported types: `Action = (pressed: boolean, value: Vector3) -> ()`,
`Device`, `KeySpec = string | { string }`, `Layout`, `Placement`, `HapticSide`,
`HapticPreset`, `VRHand`, `VRPart`, `VRPose`, `MouseLook`.

| Call | What it does |
|---|---|
| `RazorInput:input(input, gameProcessed?)` | Route one `InputObject`. Call from all three phases (section 2 of the skill). |
| `RazorInput:bindAction(name, action, ...)` | Named bind; `...` are key names and/or controls. Binding the same name again replaces it. |
| `RazorInput:bindAxis(name, action, ...)` | Same, and also accepts `createAxis` tables. |
| `RazorInput:bindAction(action, ...)` / `bindAxis(action, ...)` | Unnamed bind: can't be unbound, ignores layouts. Avoid. |
| `RazorInput.createAxis(up, down, left, right)` | `{ up, down, left, right }` key names for an axis. |
| `RazorInput:unbind(name)` | Its keys stop firing and its controls stop calling it. |
| `RazorInput:createLayout(name, layout)` | Add or replace a layout; `"Default"` can't be replaced. Replacing the active one re-applies it. |
| `RazorInput:setLayout(name)` | Switch every named bind's keys and every control's placement. Held keys are released (`action(false, Vector3.zero)`). |
| `RazorInput:removeLayout(name)` | Removing the active one switches to `"Default"`. |
| `RazorInput:currentLayout(): string`, `RazorInput:getLayouts(): { string }` | `getLayouts` lists `"Default"` first. |
| `RazorInput:getLayout(name?): Layout?` | A copy (active layout by default) with everything left out filled in from `"Default"`. |
| `RazorInput.layoutChanged` | Signal(layoutName), fires when `setLayout` switches. |
| `RazorInput:device(): Device`, `RazorInput.deviceChanged` | `"KeyboardMouse"`, `"Touch"`, `"Gamepad"`, `"VR"`. |
| `RazorInput.mouseLook(config?)` | Mouse movement as a look source (below). |
| `RazorInput.Touch`, `.Haptics`, `.VR` | Submodules (below). |

`Layout = { keys: { [bindName]: { KeySpec } }?, touch: { [controlName]: Placement }? }`.
A `keys` entry of `{}` leaves that bind with no keys. `Placement` fields:
`position: UDim2`, `size` (pixels for buttons and thumbsticks, `UDim2` for
touchpads), `zone: { position: UDim2, size: UDim2 }` (dynamic thumbsticks),
`anchorPoint: Vector2` (touchpads), `visible: boolean` (`false` hides the
control and stops it taking touches; it shows only when enabled *and* visible).

### Key names

- Any `Enum.KeyCode` name: `"W"`, `"Space"`, `"LeftShift"`, `"ButtonA"`,
  `"ButtonR2"`, `"DPadUp"`, `"Thumbstick1"`.
- Mouse: `"MouseButton1"`/`"MouseLeftButton"`, `"MouseButton2"`/`"MouseRightButton"`,
  `"MouseButton3"`/`"MouseMiddleButton"`, `"MouseWheel"`, `"MouseWheelUp"`, `"MouseWheelDown"`.
- VR aliases (also fired by a gamepad's matching key): `VRLeftTrigger`=`ButtonL2`,
  `VRRightTrigger`=`ButtonR2`, `VRLeftGrip`=`ButtonL1`, `VRRightGrip`=`ButtonR1`,
  `VRLeftStick`=`Thumbstick1`, `VRRightStick`=`Thumbstick2`,
  `VRLeftStickClick`=`ButtonL3`, `VRRightStickClick`=`ButtonR3`,
  `VRButtonA`/`B` (right controller), `VRButtonX`/`Y` (left controller).
- Wheel names fit in axes: `createAxis("MouseWheelUp", "MouseWheelDown", "Z", "X")`.

### Values passed to `action(pressed, value)`

| Source | `pressed` | `value` |
|---|---|---|
| Keyboard key, gamepad button | `true` on Begin and Change, `false` on End | `InputObject.Position` |
| Trigger (`ButtonL2`/`ButtonR2`) | `true` from first report until release, again on every change | pull 0-1 in `Z` |
| Gamepad stick (`Thumbstick1`/`2`) | `true` on every change | raw direction in `X`/`Y`, no deadzone |
| `createAxis` keys | state of the key that changed | `(right - left, up - down, 0)` |
| Mouse button | press and release, skipped if the press was `gameProcessed` | cursor position |
| Mouse wheel | a tap per step: `true` then `false` | `(0, ±1, 0)` (`+` scrolling up), then zero |
| Touch thumbstick | held | `(x, y, 0)`, y up, 0-1 after deadzone |
| Touch button | held (any finger) | touch position |
| Touch toggle | on/off state | touch position |
| Touchpad, mouse look | active | `(delta.X, -delta.Y, 0)` (y up) |
| VR pose source | tracked | world position |

## Touch controls and gestures

Controls live in a `RazorTouch` ScreenGui (`DisplayOrder` 5, `CoreUISafeInsets`,
`ResetOnSpawn = false`) created on first use under `PlayerGui`; pass `parent`
to put one in your own UI.

| Function | Description |
|---|---|
| `Touch.thumbstick(config?)`, `Touch.button(config?)`, `Touch.toggle(config?)`, `Touch.touchpad(config?)` | Create a control (client only). |
| `Touch.gestures(config?)` | A gesture recognizer. |
| `Touch.setVisibility("auto" \| "always" \| "never")`, `Touch.isVisible()` | `"auto"`: shown while the last input was touch, never in VR. Hiding releases held controls. |
| `Touch.setDefaultControlsEnabled(enabled)` | Roblox's own thumbstick and jump button (`GuiService.TouchControlsEnabled`). |
| `Touch.gui()` | The `RazorTouch` ScreenGui. |
| `Touch.releaseAll()` | Release every held control and gesture in progress. |
| `Touch.process(input, gameProcessed?)` | Route one touch; `true` if a control took it. `RazorInput:input` calls it. |
| `Touch.theme` | Default look (`base`, `baseTransparency`, `stroke`, `strokeTransparency`, `knob`, `knobTransparency`, `accent`, `text`, `font`); change before creating controls. |

Every control accepts `name`, `priority` (buttons 30, sticks 20, touchpads 10;
higher and newer get touches first), `parent`, `theme`; has `setEnabled(enabled)`,
`destroy()`, `enabled`, `destroyed` and `root` (its hit area).

**Thumbstick**: `position` (default bottom-left), `size` 140, `knobScale` 0.45,
`deadzone` 0.12, `hitScale` 1.35, `dynamic` false, `zone` (dynamic: left 45%,
bottom 70%), `follow` true, `hideWhenIdle` false, `baseImage`, `knobImage`.
Fields `value: Vector2` (y up), `active`, `base`, `knob`; signal
`changed(value, active)`.

**Button / toggle**: `position` (default bottom-right), `size` 72, `shape`
`"circle"`/`"rounded"`, `text`, `image`, `iconColor`, `backgroundImage`,
`pressedImage`, `onImage` (toggle), `hitScale` 1.15, `on` (toggle start).
Fields `on`, `held`, `visual`; signal `changed(on)`; `toggle:set(on, silent?)`,
`button:setText(text)`, `button:setIcon(image)`,
`button:setImages(background, pressed?, on?)` (only for buttons made with `backgroundImage`).

**Touchpad**: `position`/`size`/`anchorPoint` (default right 55% of the
screen), `sensitivity` 1, `debug` (outline). Signal `moved(delta, position, active)`,
delta in screen space (y down), one last zero delta when the finger lifts. One
finger at a time; extra fingers fall through to gestures.

**Gestures**: config `tapTime` 0.25, `tapDistance` 12, `doubleTapTime` 0.3,
`longPressTime` 0.5, `swipeDistance` 60, `swipeTime` 0.3, `region` (only
touches starting inside this `GuiObject`). Signals: `tap(position)` (also both
taps of a double tap), `doubleTap(position)`, `longPress(position)`,
`swipe(direction "Up"|"Down"|"Left"|"Right", delta, speed)`,
`pan(delta, position, state "began"|"changed"|"ended")`,
`pinch(scale, deltaScale, center)`, `rotate(angle, deltaAngle, center)` (radians,
clockwise positive). Pinch/rotate fingers never end as a tap or swipe. Methods
`setEnabled`, `destroy`.

## Mouse look

`RazorInput.mouseLook({ sensitivity = 1, button = nil, name = "MouseLook" })`.
`button` (`"MouseButton1"`/`"2"`/`"3"`) reports only while held; a press that
landed on UI doesn't start it. Signal `moved(delta, position, active)` like a
touchpad (y down); `look.active`; `look:setEnabled(enabled)`, `look:destroy()`.
The delta is `InputObject.Delta`, which works with the cursor locked or free.

## Haptics

| Function | Description |
|---|---|
| `Haptics.pulse(strength?, duration?, side?)` | Strength 0-1 (default 1), seconds (default 0.1). Replaces the pulse or waveform on that side. |
| `Haptics.play(preset, side?)` | `"UIHover"`, `"UIClick"`, `"UINotification"`, `"GameplayExplosion"`, `"GameplayCollision"`; playing again restarts. |
| `Haptics.waveform(keys, side?)` | `{ FloatCurveKey }`, time in ms, value 0-1. |
| `Haptics.stop(side?)` | One side, or everything. |
| `Haptics.setEnabled(enabled)`, `Haptics.isEnabled()` | Off stops what's playing and ignores later calls. |

`side` is `"Both"` (default), `"Left"` or `"Right"` (a VR hand or a side of a
gamepad). Client only. Effects are made once in a `RazorHaptics` folder in
`Workspace` and replayed. Where Roblox can't vibrate (at the time of 0.1.7: PC
VR, Android 11 and older, controllers on macOS 15+, controllers on phones)
calls do nothing.

## VR

`VR.enabled()`, `VR.enabledChanged`, `VR.hand("Left" | "Right", config?)`,
`VR.head(config?)` (pose sources: signal `moved(cframe, localCFrame, tracked)`,
fields `cframe`, `localCFrame`, `tracked`, `setEnabled`, `destroy`; updated
every frame right after the camera; a last `tracked = false` when tracking is
lost), `VR.pose(part)` and `VR.localPose(part)` (`"Head"`, `"LeftHand"`,
`"RightHand"`, returning `(CFrame, tracked)`), `VR.toWorld(localCFrame)`,
`VR.pointer(hand, length = 1000): Ray?`, `VR.pulse(hand, strength?, duration?)`,
`VR.stopHaptics(hand?)`, `VR.recenter()`.

## Signals and threading

Every razorinput signal has `connect(fn)` and `once(fn)` (lowercase, colon
call), returning a connection with `disconnect()`. Listeners run in their own
thread (`task.spawn`), as do actions called by touch controls. Actions called
by keys and mouse buttons run synchronously inside `RazorInput:input`.

## Gotchas from the source

- Keys and gamepad buttons ignore `gameProcessed`; filter them before
  forwarding (skill section 2). Mouse buttons, the wheel and touches respect it.
- A key event in the `Cancel` state counts as pressed for key binds (anything
  but `End` is `true`). If something else can cancel a held key, expect a
  missing release and clear state yourself.
- Only presses that reached a bind get a mouse release, so a click that
  started on UI never "releases" into the game.
- `bindAction` with a `createAxis` table warns and skips it; use `bindAxis`.
- `Touch.gui()` asserts it runs on the client and waits for `PlayerGui`.
- A layout `touch` placement for a name no control has does nothing; controls
  created after `setLayout` pick up the active layout.

## Prompt helper

Text (and gamepad image) for a bind's current key on a device, read from the
active layout so rebinding updates the prompt:

```lua
-- in client/InputController.luau
local MOUSE_LABELS: { [string]: string } = {
    MouseButton1 = "LMB", MouseLeftButton = "LMB",
    MouseButton2 = "RMB", MouseRightButton = "RMB",
    MouseButton3 = "MMB", MouseMiddleButton = "MMB",
    MouseWheel = "Wheel", MouseWheelUp = "Wheel up", MouseWheelDown = "Wheel down",
}

local function isPadKey(name: string): boolean
    return string.find(name, "^Button") ~= nil
        or string.find(name, "^DPad") ~= nil
        or string.find(name, "^Thumbstick") ~= nil
end

-- Label and optional image for the first key of `bindName` that suits `device`.
function mod.prompt(bindName: string, device: string): (string?, string?)
    local layout = RazorInput:getLayout()
    local allKeys = if layout then layout.keys else nil
    local keys = if allKeys then allKeys[bindName] else nil
    if not keys then
        return nil, nil
    end
    local pad = device == "Gamepad" or device == "VR"
    for _, spec in keys do
        if type(spec) ~= "string" or isPadKey(spec) ~= pad then
            continue
        end
        local mouse = MOUSE_LABELS[spec]
        if mouse then
            return mouse, nil
        end
        local keyCode = Enum.KeyCode:FromName(spec)
        if keyCode then
            local image = if pad then UserInputService:GetImageForKeyCode(keyCode) else ""
            return UserInputService:GetStringForKeyCode(keyCode), if image ~= "" then image else nil
        end
    end
    return nil, nil
end
```

Touch has no key: show the on-screen control's icon instead. VR alias names
(`VRRightTrigger`) aren't KeyCodes, so bind the pad name too if VR players
need prompts. Re-read prompts on `deviceChanged` and `layoutChanged`; in Vide:

```lua
local vide = use "vide"

mod.device = vide.source(RazorInput:device())
mod.layout = vide.source(RazorInput:currentLayout())

function mod:start()
    RazorInput.deviceChanged:connect(function(device: string)
        mod.device(device)
    end)
    RazorInput.layoutChanged:connect(function(name: string)
        mod.layout(name)
    end)
end
-- a view: local label = vide.derive(function() Input.layout(); return Input.prompt("Fire", Input.device()) end)
```

## Sending intent

Continuous intent from a fixed tick (see the `.blink` file in the skill):

```lua
-- client/DriveController.luau
local Net = use "./connection/Input"
local RazorInput = use "razorinput"

local SEND_EVERY = 1 / 20
local RESEND_EVERY = 0.5 -- unreliable packets drop; repeat the current state
local DEADZONE = 0.15

local move = Vector2.zero
local sent: Vector2? = nil
local seq = 0
local lastSend = 0

-- Deadzone and 1/32 steps, so stick jitter isn't a change worth sending.
local function quantise(v: Vector2): Vector2
    if v.Magnitude < DEADZONE then
        return Vector2.zero
    end
    return Vector2.new(math.round(v.X * 32) / 32, math.round(v.Y * 32) / 32)
end

function mod:start()
    RazorInput:bindAxis("Drive", function(active: boolean, direction: Vector3)
        move = if active then quantise(Vector2.new(direction.X, direction.Y)) else Vector2.zero
    end, RazorInput.createAxis("W", "S", "A", "D"), "Thumbstick1", RazorInput.Touch.thumbstick({ name = "Drive" }))
end

function mod:beat(_dt: number)
    local now = os.clock()
    if now - lastSend < (if move ~= sent then SEND_EVERY else RESEND_EVERY) then
        return
    end
    lastSend = now
    sent = move
    seq = (seq + 1) % 65536
    Net.moveIntent.fire({ seq = seq, move = { move.X, move.Y } })
end
```

Bind it only while driving (bind on enter; on exit `unbind("Drive")` and send
one zero). A press goes out on its edge:

```lua
RazorInput:bindAction("Ability1", function(pressed: boolean)
    if pressed then
        Net.useAbility.fire({ slot = 1, aim = workspace.CurrentCamera.CFrame.LookVector })
    end
end, "Q", "ButtonX")
```

Server side, with `RateLimitService` from `chnlk-security`:

```lua
-- server/DriveService.luau
local Net = use "./connection/Input"
local RateLimit = use "./RateLimitService"

type Intent = { move: Vector2, seq: number, at: number }
local intents: { [Player]: Intent } = {}

local function newer(seq: number, last: number): boolean
    return (seq - last) % 65536 < 32768 -- u16 wraps
end

function mod:start()
    Net.moveIntent.on(function(player: Player, data)
        if not RateLimit.allow(player, "moveIntent", 10, 25) then
            return
        end
        local x, y = data.move[1], data.move[2]
        -- NaN fails every comparison, so test it first; the range check also rejects inf
        if x ~= x or y ~= y or math.abs(x) > 1 or math.abs(y) > 1 then
            return
        end
        local last = intents[player]
        if last and not newer(data.seq, last.seq) then
            return -- an older packet arriving late
        end
        local move = Vector2.new(x, y)
        if move.Magnitude > 1 then
            move = move.Unit -- diagonal keys give 1.41
        end
        intents[player] = { move = move, seq = data.seq, at = os.clock() }
    end)

    Net.useAbility.on(function(player: Player, data)
        if not RateLimit.allow(player, "useAbility", 3, 2) then
            return
        end
        local length = data.aim.Magnitude
        if length ~= length or length < 0.5 or length > 1.5 then
            return -- should be a unit vector; this also rejects NaN and inf
        end
        -- check the slot is unlocked, the cooldown is over and the player can act, then use aim.Unit
    end)
end

-- What the simulation reads. Stale input (dropped packets, an alt-tabbed client) counts as none.
function mod.intent(player: Player): Vector2
    local intent = intents[player]
    if not intent or os.clock() - intent.at > 1 then
        return Vector2.zero
    end
    return intent.move
end

function mod:playerRemoving(player: Player)
    intents[player] = nil
end
```
