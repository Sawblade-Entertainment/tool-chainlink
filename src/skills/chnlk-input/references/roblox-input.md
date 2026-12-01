# Roblox input APIs

Checked against the Creator Hub docs in November 2026. Roblox changes these
often: before writing code that depends on a detail here, confirm it with the
Studio MCP's `rbx-docs-search` skill (`http_get` on
`https://create.roblox.com/docs/reference/engine/classes/<Class>.md` or
`https://create.roblox.com/docs/input/input-action-system.md`).

## Contents

- Which API
- UserInputService
- Input Action System
- ContextActionService
- Default bindings and reserved keys
- Sinking default controls
- Mouse lock and the cursor
- Device detection and glyphs
- Haptics

## Which API

| API | Status | Use for |
|---|---|---|
| Input Action System (`InputContext`, `InputAction`, `InputBinding`) | Roblox's recommended cross-platform layer; the default player scripts use it (`Workspace.PlayerScriptsUseInputActionSystem`) | New cross-device controls in a project without razorinput |
| `UserInputService` events and polling | Current | Raw input; what ChainLink's `mod:input` and razorinput are built on |
| `ContextActionService:BindAction` and friends | "Not recommended for new work and planned for deprecation" | Nothing new; leave existing binds working until they are migrated |

## UserInputService

- `InputBegan`, `InputChanged`, `InputEnded` pass `(input: InputObject, gameProcessedEvent: boolean)`.
  ChainLink's client bootstrapper forwards them as `mod:input(input, gameProcessed, phase)`.
- `InputObject`: `UserInputType` (Keyboard, MouseButton1, MouseMovement, Touch,
  Gamepad1...), `KeyCode` (`None` for mouse and touch), `UserInputState`
  (Begin, Change, End, Cancel), `Position` (screen position; trigger pull in `Z`,
  stick direction in `X`/`Y`), `Delta`.
- `gameProcessedEvent` is true when the input went to a focused `TextBox`, to
  UI that sinks it, to gamepad UI selection or to core UI. Drop presses that
  are processed; keep releases, or a key held before chat opened never lets go.
  The docs' sample that returns early on processed `InputEnded` has that bug.
- Polling: `IsKeyDown(keyCode)`, `GetKeysPressed()`,
  `IsGamepadButtonDown(Enum.UserInputType.Gamepad1, keyCode)`,
  `GetGamepadState(Enum.UserInputType.Gamepad1)` (an `InputObject` per input,
  triggers in `Position.Z`, sticks in `Position.X`/`Y`). Good for continuous
  values read every frame (vehicle throttle and steering). Polling skips
  `gameProcessed`, so gate it yourself: skip keys while
  `UserInputService:GetFocusedTextBox()` is set and while the window is
  unfocused (`WindowFocusReleased`/`WindowFocused`).
- `TextBoxFocused`/`TextBoxFocusReleased`, `WindowFocusReleased`/`WindowFocused`,
  `LastInputTypeChanged`, `GetLastInputType()`.
- `OnScreenKeyboardVisible`, `OnScreenKeyboardSize`, `OnScreenKeyboardPosition`:
  keep inputs above the phone keyboard (`chnlk-ui-design`).

## Input Action System

- **`InputContext`**: groups actions. `Enabled` (turning it off sends a final
  "end" for held inputs), `Priority` (higher runs first), `Sink` (its bound
  KeyCodes don't reach lower-priority contexts; same priority still receives).
  Nested contexts do nothing. Typical: `PlayContext` for gameplay, a menu
  context enabled while a menu is open.
- **`InputAction`**: `Type` = `Bool` (press/release; analog triggers use the
  binding's thresholds), `Direction1D` (0..1 or -1..1), `Direction2D`
  (`Vector2`), `Direction3D` (`Vector3`), `ViewportPosition` (screen pixels).
  Events `Pressed`, `Released` (Bool only) and `StateChanged(value)`;
  `GetState()`; `Enabled`; `DisplayName`; `PreferredBinding` (the child
  binding matching `UserInputService.PreferredInput`). An action with no
  ancestor context registers to a default one.
- **`StateChanged` fires once per change**, so a stick held still fires once.
  For held analog input, poll `GetState()` every frame and multiply by `dt`.
- **`InputBinding`** (one per device per action): `KeyCode` (including
  `MouseDelta`, `TouchDelta`, `MousePosition`, `Touch`), composite `Up`/`Down`/
  `Left`/`Right`/`Forward`/`Backward`, `UIButton` (a `GuiButton` for touch),
  `PressedThreshold`/`ReleasedThreshold`, `Scale` (e.g. `0.01` for pixel
  deltas), `Vector2Scale`, `Vector3Scale`, `ResponseCurve`,
  `ClampMagnitudeToOne`, `PrimaryModifier`/`SecondaryModifier` (a key that must
  be held), `UIModifier`, `PointerIndex`, `DisplayName`, `DisplayImage`,
  `Type` (`Automatic` = hardware, `Scriptable` = driven by `binding:Fire(state)`).
  `InputAction:Fire` is deprecated in favour of a `Scriptable` binding.
- **Display**: `InputActionLabel` (a `GuiObject` that shows the right key for
  an action and updates on device change or rebind; beta at the time of
  writing, enabled under File > Beta Features), or read `PreferredBinding` and
  fall back to `GetStringForKeyCode`/`GetImageForKeyCode`.
- **Input Action Manager** (Window > Input > Input Action Manager) edits
  contexts in a grid, flags missing and duplicate bindings, and shows live
  action values during a solo play test.
- **In ChainLink**: instances made in Studio live in the place file, which
  ChainLink doesn't sync back to the repo. Build contexts from the client
  InputController with `new "InputContext"` / `new "InputAction"` /
  `new "InputBinding"` (parenting each to the one above, and the context under
  `ReplicatedStorage` as the docs recommend), or keep them as an `.rbxmx`
  under `shared/`. Check in a play test that the actions fire and that typing
  in chat doesn't trigger them.

## ContextActionService

`BindAction(name, fn, createTouchButton, ...inputs)` and
`BindActionAtPriority` call `fn(actionName, state, input)` and expect
`Enum.ContextActionResult.Sink` or `Pass`; the most recent bind for an input
wins until unbound. The touch buttons it creates are hard to style and place.
Roblox lists the binding methods as planned for deprecation: migrate to the
Input Action System or razorinput when you touch that code anyway, and write
nothing new with them.

## Default bindings and reserved keys

Reserved, can't be overridden: Esc and gamepad Start (Roblox menu), F9
(developer console), F11, F12, PrintScreen.

Taken unless the feature is turned off: `/` chat, Tab player list, backquote
backpack, 0-9 tool slots, Backspace drop tool, `\` and gamepad Select (UI
selection mode, while `GuiService.GuiNavigationEnabled`), Shift (mouse lock,
while `StarterPlayer.EnableMouseLockOption`), mouse click / R2 use tool,
L1/R1 swap tools.

Character and camera defaults: WASD/arrows and the left stick move, Space and
the touch jump button jump, right-drag / right stick / touch drag turn the
camera, wheel / I and O / right-stick click / pinch zoom.

Turning features off: `StarterGui:SetCoreGuiEnabled(Enum.CoreGuiType.Backpack, false)`
(also `PlayerList`, `Chat`),
`StarterPlayer.EnableMouseLockOption` in the place (or `player.DevEnableMouseLock`
from a server script), `GuiService.TouchControlsEnabled = false` for Roblox's
touch thumbstick and jump button.

## Sinking default controls

The default player scripts handle movement and jump through Input Action
System contexts. A context of yours with a higher `Priority` and `Sink = true`
that binds the same KeyCode stops theirs from receiving it (this is the docs'
own example for an inventory screen). razorinput listens to UserInputService
events, so it doesn't sink anything itself; if you sink a default control with
a context, check in a play test that your razorinput bind still fires and
isn't marked `gameProcessed`.

## Mouse lock and the cursor

- `UserInputService.MouseBehavior`: `Default`, `LockCenter`,
  `LockCurrentPosition`. `InputChanged` still reports mouse deltas while locked.
- A visible `GuiButton` with `Modal = true` overrides it (unless the right
  mouse button is down): use one in menus of a locked-cursor game.
- The default camera scripts also set `MouseBehavior` (right-drag, shift lock,
  first person). Set your value each frame after the camera with
  `RunService:BindToRenderStep(name, Enum.RenderPriority.Camera.Value + 1, fn)`,
  or use your own camera (`Camera.CameraType = Enum.CameraType.Scriptable`).
- `UserInputService.MouseIconEnabled` hides the cursor; `MouseIcon` sets an
  asset (use `asset "ui/cursor.png"`).

## Device detection and glyphs

- `UserInputService.PreferredInput` (`Enum.PreferredInput.KeyboardAndMouse`,
  `Gamepad`, `Touch`, `MicroGamepad` for remotes without a stick). Watch it
  with `GetPropertyChangedSignal("PreferredInput")`. Roblox recommends it over
  `GetLastInputType()`, which thrashes between MouseMovement and Keyboard (and
  Touch and Gamepad) and returns values like `TextInput` and `Focus`.
- `TouchEnabled` is true on touch-screen laptops: not an "is mobile" check.
- `GetStringForKeyCode(keyCode)`: the key to press on the player's keyboard
  layout (`KeyCode.Q` is "A" on AZERTY). `GetImageForKeyCode(keyCode)`: the
  glyph for the connected Xbox or PlayStation pad; check for an empty string
  before showing it.
- `ProximityPrompt.KeyboardKeyCode` / `GamepadKeyCode`: prompts render their
  own glyphs.
- Studio's Controller Emulator tests gamepad input without a pad.

## Haptics

`HapticService` (motors per gamepad) is superseded by `HapticEffect`
(waveforms, looping, spatial attenuation, preset types). razorinput's
`Haptics` wraps `HapticEffect`; without razorinput, use `HapticEffect`
directly and read its class page first.
