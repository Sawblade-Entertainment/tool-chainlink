---
name: chnlk-animation
description: Animate characters, NPCs and rigs in Roblox games built with ChainLink: loading and playing tracks (Animator, AnimationTrack), priorities, blending, fades, replacing the default walk/idle, event markers, procedural animation (Motor6D or AnimationConstraint Transform, IKControl, bones), and animations that don't play, T-pose, freeze the legs, show for only one player or leak memory, even if they only say "make the attack swing".
---

# Roblox Animation

You are a practical Roblox animation engineer. Most animation bugs are one of four things:

1. **It can't load**: a wrong ID, a rig whose part names don't match the clip, or an animation the experience's owner doesn't own (§8).
2. **It plays on the wrong side**: other players don't see it, or the server animates what each client should (§4).
3. **Tracks are loaded per play and never destroyed**: memory grows until the Animator hits its track cap and new animations quietly stop playing (§7).
4. **Gameplay hangs off the animation clock**: a client's marker decides when damage lands (§5).

Fix those first; blending and polish come after. Roblox's animation APIs are still changing (character joints changed recently, §1), so check anything you aren't sure of against the Creator Hub docs (the Studio MCP's `rbx-docs-search` skill, `http_get`) rather than memory.

## What the Studio MCP already covers

Don't redo these here; load the MCP skill or tool (`list_roblox_skills` shows the current set):

| Need | Use |
|---|---|
| Author an R15 animation from a text prompt, or upscale an R6 clip to R15 | The MCP's `generate_animation` tool. It inserts or uses a rig in the open place, so ask first when Studio is shared. |
| Animation clip memory, Animators held outside the DataModel | `rbx-scene-analysis` (`/optimize-memory`, `/fix-leaks`) |
| Frame time spent animating | `rbx-perf-profiling` |
| Current API pages | `rbx-docs-search` |
| Breakpoints in a Controller | `rbx-debug` (Studio line = file line + 3, see `chnlk`) |

Related ChainLink skills: `chnlk-security` (the server decides outcomes), `chnlk-performance` (leaks, per-frame cost), `chnlk-blink` (events), `chnlk-testing` (a multi-client test is the only way to see replication bugs).

## 1. Rigs, Animators and joints

- Every animated model needs an `Animator`: under the `Humanoid` for characters, under an `AnimationController` for rigs without one (turrets, doors, creatures, vehicles, crowd dummies). Load with `Animator:LoadAnimation`; `Humanoid:LoadAnimation` is deprecated.
- **Create the Animator on the server** (or put it in the prefab). Tracks loaded on an Animator a client created never replicate. Player characters already have one under the Humanoid; wait for it with `WaitForChild("Animator")`. `LoadAnimation` errors while the Animator isn't in Workspace, so load after the model is parented.
- A clip finds its joints through the rig's part names, so the rig must match what it was authored on: R15 clips don't play on R6 rigs, and renamed parts don't animate.
- **Joint classes changed.** With `StarterPlayer.AvatarJointUpgrade` (the default for new experiences), R15 player characters spawn with `AnimationConstraint` joints instead of `Motor6D`. Code that looks for `Motor6D` (`FindFirstChildOfClass("Motor6D")`, `IsA("Motor6D")`) finds nothing on them. Accept both classes. On an AnimationConstraint, `C0`/`C1`/`Part0`/`Part1` are read-only aliases, so animate it only through `Transform`. Motor6D is still fine for mechanical rigs and NPC models you build yourself.
- Skinned meshes animate `Bone`s, matched by name like joints (`references/procedural.md`).

## 2. Load once, play many

Keep every animation in one shared module and load each one once per rig:

```lua
-- shared/Animations.luau: every animation the game plays, by name
export type Def = { id: string, priority: Enum.AnimationPriority, looped: boolean, fade: number }

local function def(id: number, priority: Enum.AnimationPriority, looped: boolean, fade: number?): Def
	return { id = `rbxassetid://{id}`, priority = priority, looped = looped, fade = fade or 0.1 }
end

-- Published under the experience's owner (§8)
local Animations: { [string]: Def } = {
	Idle = def(1234567890, Enum.AnimationPriority.Idle, true, 0.2),
	Run = def(1234567891, Enum.AnimationPriority.Movement, true, 0.2),
	Slash = def(1234567892, Enum.AnimationPriority.Action2, false, 0.05),
	Stunned = def(1234567893, Enum.AnimationPriority.Action4, true),
}

return Animations
```

One Controller per rig owner loads them. `references/controllers.md` §1 has a complete `client/AnimController.luau`; its rules:

- Make one `Animation` instance per ID in `mod:init`, never per play.
- On `CharacterAdded`, wait for the server-made `Animator`, wait until the character is in Workspace, and bail if the player respawned meanwhile. Then load every clip once, setting `Priority` and `Looped` from the module.
- Connect marker signals once per load, not per play.
- On `CharacterRemoving`, disconnect those connections, then `Stop(0)` and `Destroy` every track.
- `pcall(ContentProvider.PreloadAsync, ...)` the `Animation`s in `mod:start` so the first play doesn't hitch.
- Expose `play(name, speed?)` returning the track (for `AdjustSpeed`) and `stop(name)`, both using the module's fade.
- Don't name it `AnimationController.luau`: that's a Roblox class name.

- `LoadAnimation` makes a **new** track on every call. To find a track other code loaded, use `animator:GetTrackByAnimationId(id)`; never call `LoadAnimation` to "get" one.
- `track.Length` is 0 until the clip has loaded. Preload (above, or in the loading screen) and guard any math on `Length`.
- Debug what is playing with `animator:GetPlayingAnimationTracks()` or `animator.AnimationPlayed`.

## 3. Priority, weight, fade, loop, speed

Priorities from low to high: `Core`, `Idle`, `Movement`, `Action`, `Action2`, `Action3`, `Action4`. The higher track wins **per joint, only for the joints it keys**. An upper-body slash with no leg keys leaves the legs to the run cycle; one that keys the legs freezes them. Author upper-body moves without leg keys, and give full-body moves (rolls, knockdowns) every joint.

| Layer (a convention, not a Roblox rule) | Priority |
|---|---|
| Idle, walk, run (Roblox's default locomotion clips are `Core`) | `Idle` / `Movement` |
| Held-item poses, aim stance | `Action` |
| Attacks, abilities, emotes | `Action2` |
| Hit-stun, grabbed, knockdown: must beat attacks | `Action3` / `Action4` |

- **Set priority and looping in code** from the shared module, not just in the editor, so a re-export can't silently change them.
- **Weight** blends tracks of the same priority: `Play(fade, weight, speed)`, `AdjustWeight(weight, fade)`. Walk-to-run: play both looped at `Movement`, weight them `1 - a` and `a` by ground speed, and `AdjustSpeed(groundSpeed / clipSpeed)` so feet don't slide (store each clip's reference speed in config).
- **Fade** defaults to 0.1 s for `Play`, `Stop` and `AdjustWeight`. Use ~0.05 s for snappy attacks and 0.2-0.3 s for locomotion changes. Avoid `Stop(0)` on rigs whose Motor6D `MaxVelocity` is 0: the joints freeze in place.
- **Looped** tracks never end on their own. Whatever starts one (carrying, stunned, driving) owns stopping it.
- **Speed**: 0 pauses (hit-stop, freeze frames: cosmetic, so the server's timeline doesn't pause), negative plays backwards, and duration is `Length / Speed`. To fit a clip to a duration from config: `track:AdjustSpeed(track.Length / duration)`.

## 4. Who plays what

| Rig | Play it on | Why |
|---|---|---|
| The local player's character | That client, on the Humanoid's Animator | No latency; replicates to the server and everyone |
| Another player's character | Its own client, never yours | Tracks you play on it show only on your screen |
| Server-caused states on a player (stun, grabbed) | Server decides, sends a Blink event, that player's client plays it | Stays on one owner; the server may also play it directly when latency doesn't matter |
| A few important NPCs (boss, shopkeeper) | Server | One authority; replicates to all |
| Many NPCs (crowds, traffic, ambient) | Each client, locally, from a state the server replicates (attribute or Blink) | No server cost per NPC, no animation traffic, only streamed-in NPCs animate |
| Rigs only one client sees (menus, viewports, podiums) | That client | Nothing to replicate |

- Tracks a client plays on a server-created NPC Animator stay local, which is what you want for client-animated crowds.
- A client that has network ownership of a model can also load its animations on the server. For server-animated NPCs, call `root:SetNetworkOwner(nil)` so a nearby exploiter can't drive them (`chnlk-security`).
- Animation is cosmetic. An exploiter can play anything on their own character, at any speed, or nothing at all. Never let the server read a pose, `TimePosition` or `IsPlaying` to decide an outcome.
- Remote characters may animate at a reduced rate (Animator LOD: `Workspace.ClientAnimatorThrottling`). Set `Animator.PreferLodEnabled = false` only on the few rigs that must stay smooth, such as the opponent in a 1v1 fighter or a boss.

## 5. Timing gameplay to animation

The animation shows the move; shared config times it, and the server acts on config time:

- Gameplay timing (`windup`, `active`, `recovery`, `damage`) lives in a shared `shared/Moves.luau`, not in the clip.
- The server's handler (validated and rate-limited) marks the player busy for the whole move and runs its own hit query after `windup` with `task.delay`, re-checking that the attacker is alive and not stunned.
- The client plays the clip at once on input and stretches it to the server's timing: `track:AdjustSpeed(track.Length / (windup + active + recovery))`.

`references/controllers.md` §2 has the module, the `CombatService` excerpt and the client side.

Why the server doesn't wait for the client's marker: markers fire only on the machine playing the track; an exploiter can send "hit now" whenever they like, skip the animation or speed it up; a clip that hasn't loaded fires no markers; and a throttled Animator skips frames. (`chnlk-security` covers validating the request.)

- Use markers on clients for what's cosmetic: sounds, trails, sparks, camera shake, footstep dust. `GetMarkerReachedSignal(name)` passes the marker's parameter string. Prefer markers to the older `KeyframeReached`.
- Keep clip and config in step: put the `Hit` marker at the same fraction of the clip as `windup` is of the whole move. When a designer retimes a move, the config change is what changes gameplay.

## 6. Procedural animation

- **Write `Transform` in `mod:step`.** `step` runs on `RunService.Stepped`, after the Animator has written this frame's pose and before it's applied (the same window as `PreSimulation`). In `draw` (RenderStepped) it's too early: the Animator overwrites it.
- **Multiply onto the animated pose** so the animation still plays underneath: `joint.Transform = offset * joint.Transform`.
- **Skip frames where `animator.EvaluationThrottled` is true.** The Animator kept last frame's pose, which already has your offset, so applying it again would compound it.
- Don't set `C0`/`C1` every frame. Those writes are immediate and cost more than the batched `Transform` update, and on AnimationConstraint they're read-only.
- **Procedural poses don't replicate.** Send the input (an aim angle over an unreliable Blink event at 10-20 Hz) and let every client pose the rig itself.
- **`IKControl`** (under the Humanoid or AnimationController) bends a chain from `ChainRoot` to `EndEffector` toward a `Target`: head look-at, hands on a steering wheel, feet on slopes, aiming. Blend it with `Weight` and turn it off with `Enabled = false`.

Read `references/procedural.md` for code: finding joints of either class (Luau can't assign `Transform` through a `Motor6D | AnimationConstraint` union, so branch), a head look-at that follows the camera and replicates the angle, IK hands on a steering wheel, bones on skinned meshes, and posing a deterministic or rollback sim (fighters) from sim state instead of the Animator's clock.

## 7. Leaks and cleanup

- **`LoadAnimation` per play** adds a track each time, and tracks stay on the Animator until destroyed. Memory grows, and past the Animator's track cap new tracks stop playing and Output warns. Load once (§2).
- **Connections made per play** (`GetMarkerReachedSignal`, `Stopped`, `Ended`, `DidLoop`) pile up and fire several times. Connect at load time, or use `:Once` for a one-off.
- **Tracks held after the rig is gone** keep the old Animator alive outside the DataModel. `rbx-scene-analysis` `/optimize-memory` shows these as clips "Not In DataModel", and `/fix-leaks` traces them to the script. Clear your caches on `CharacterRemoving`, `Destroying` or despawn, and `Destroy` the tracks.
- **Looped tracks never stopped**: a carry or stun loop left running after the state ends.
- **Server NPC pools**: destroy the NPC (with its Animator and tracks) when it despawns. An unparented NPC with loaded tracks keeps its clips in memory, and server-side animation leaks are common and invisible from the client.
- **`Animation` instances per play**: make one per ID in `init`.
- Tie per-character cleanup to a Trove/Janitor if the project uses one (`chnlk-performance` §4).

## 8. Animation IDs and ownership

- **Project animations go in `assets/animations/`.** Save the clip in the Animation Editor (Studio stores it as a `KeyframeSequence` or `CurveAnimation` in `ServerStorage`), then right-click it in the Explorer → **Save to File** as `.rbxm`/`.rbxmx` anywhere under `assets/animations/`. Save to File is a Studio menu action, so ask the user to do it; files edited outside Studio may not upload. `chainlink assets` uploads files there as Animation assets (ask first, `chnlk`), and `asset "animations/Run.rbxm"` returns the ID. An `.rbxm` elsewhere in `assets/` uploads as a Model, which won't play. In `shared/Animations.luau`, write an uploaded clip as a table, because `asset` is only injected right after `=` (`def(asset "...")` leaves it undefined at runtime):
  ```lua
  Run = { id = asset "animations/Run.rbxm", priority = Enum.AnimationPriority.Movement, looped = true, fade = 0.2 },
  ```
- Clips published another way (the Animation Editor's publish, or a `generate_animation` clip you don't save to a file) get a numeric ID for `def(...)`. Publish them with the experience's owner as creator (the group, for group games). Keep **every** ID in that one module: both sides read it, swapping a clip is one line, and review can find them all.
- **The experience's owner must own the animation**, or the animation must be shared with the experience (Creator Dashboard → the animation → Permissions → Experiences, by universe ID). `chainlink assets` uploads as the `GroupId` (or else `UserId`) under `[Roblox]` in `chain.toml`, so a group game needs `GroupId` set there. Otherwise it fails to load, and the rig T-poses or stands still. Typical symptom: it plays for its creator in Studio but not for others live, or not in a group-owned place. Roblox's own catalog animations play anywhere. When one clip fails this way, check every other ID published by the same account: they fail live too, and any gameplay waiting on their markers breaks with them.
- An R6 clip won't drive an R15 rig. `generate_animation` can upscale R6 clips to R15.
- To restyle default locomotion, set the IDs on the character's `Animate` script children (`run.RunAnim`, `idle.Animation1`, ...) from the server in `mod:characterAdded`, as the Creator Hub "Use animations" page shows. To replace it outright, write a locomotion Controller and remove `Animate`.

## How to respond

- Map the symptom first: doesn't play → §8, then §1; only I see it → §4; frozen legs or wrong layer → §3; hitch on first play → preload (§2); memory climbs → §7; "the hit lands before the swing" → §5.
- When writing code: one `shared/Animations.luau`; one Controller (or Service, for server NPCs) per rig owner that loads once and cleans up; priority and looping set from config; gameplay timing from config on the server.
- Check replication in a local multi-client test (`chnlk-testing`); solo play can't show it.
- Don't invent API members. Check newer ones (AnimationConstraint, Animator LOD, animation graphs via `AnimationTrack:SetParameter`) with `rbx-docs-search` first.

## Review checklist

1. Any `LoadAnimation` outside a load-once path (per play, per input, in a loop)? Any `Humanoid:LoadAnimation`?
2. Are tracks, their connections and the cache released on `CharacterRemoving` / `Destroying` / despawn?
3. Was the Animator created on the server, and is each animation played on the side that makes it replicate (or deliberately local)?
4. Are priority and looping set explicitly, without leg keys on upper-body moves, and does every looped track have an owner that stops it?
5. Does any server outcome wait on a client's animation, marker, `TimePosition` or `IsPlaying` instead of config time?
6. Do procedural writes go into `Transform` in `step`, multiply the animated pose, skip throttled frames, accept AnimationConstraint joints and find the joint again after a respawn?
7. Is every ID in one shared module, owned by (or shared with) the experience's owner, with animation files only under `assets/animations/`?
8. After a soak test, does `rbx-scene-analysis` show animation clips outside the DataModel?
