# Animation controllers

Full examples for `SKILL.md` §2 (load once, play many) and §5 (timing gameplay to animation).

1. AnimController: the local character's animations
2. Server-timed moves

## 1. AnimController: the local character's animations

Loads every clip in `shared/Animations.luau` once per character, preloads them, connects markers once per load and destroys everything on respawn.

```lua
-- client/AnimController.luau: the local character's animations (its Animator replicates them).
-- Not "AnimationController.luau": that's a Roblox class name.
local Players = use "Players"
local ContentProvider = use "ContentProvider"
local Animations = use "/shared/Animations"

type Loaded = { tracks: { [string]: AnimationTrack }, connections: { RBXScriptConnection } }

local animations: { [string]: Animation } = {}
local loaded: Loaded? = nil

local function unload()
	if not loaded then return end
	for _, connection in loaded.connections do
		connection:Disconnect()
	end
	for _, track in loaded.tracks do
		track:Stop(0)
		track:Destroy()
	end
	loaded = nil
end

local function load(character: Model)
	unload()
	local humanoid = character:WaitForChild("Humanoid") :: Humanoid
	local animator = humanoid:WaitForChild("Animator") :: Animator -- made by the server, so tracks replicate
	if not character:IsDescendantOf(workspace) then
		character.AncestryChanged:Wait() -- LoadAnimation errors until the Animator is in Workspace
	end
	if Players.LocalPlayer.Character ~= character or not character:IsDescendantOf(workspace) then
		return -- respawned or removed while we waited
	end
	local tracks: { [string]: AnimationTrack } = {}
	for name, def in Animations do
		local track = animator:LoadAnimation(animations[name])
		track.Priority = def.priority
		track.Looped = def.looped
		tracks[name] = track
	end
	local connections = {
		-- connect once per load, never per play
		tracks.Slash:GetMarkerReachedSignal("Hit"):Connect(function(_param: string)
			-- cosmetic only: swing sound, trail, camera shake (SKILL.md §5)
		end),
	}
	loaded = { tracks = tracks, connections = connections }
end

-- Returns the track so callers can AdjustSpeed; don't keep it past this character's life
function mod.play(name: string, speed: number?): AnimationTrack?
	local track = loaded and loaded.tracks[name]
	if not track then return nil end
	track:Play(Animations[name].fade, 1, speed or 1)
	return track
end

function mod.stop(name: string)
	local track = loaded and loaded.tracks[name]
	if track and track.IsPlaying then
		track:Stop(Animations[name].fade)
	end
end

function mod:init()
	for name, def in Animations do
		local animation = new "Animation"
		animation.Name = name
		animation.AnimationId = def.id
		animations[name] = animation
	end
end

function mod:start()
	local player = Players.LocalPlayer
	player.CharacterAdded:Connect(load)
	player.CharacterRemoving:Connect(unload)
	if player.Character then
		task.spawn(load, player.Character)
	end
	local list = {}
	for _, animation in animations do
		table.insert(list, animation)
	end
	pcall(ContentProvider.PreloadAsync, ContentProvider, list) -- no hitch on first play
end
```

For server-animated NPCs, the same shape goes in a Service keyed by NPC model: load on spawn, destroy tracks and connections on despawn (`Destroying`).

## 2. Server-timed moves

The animation shows the move; shared config times it, and the server acts on config time.

```lua
-- shared/Moves.luau: gameplay timing lives here, not in the clip
export type Move = { anim: string, windup: number, active: number, recovery: number, damage: number }

local Moves: { [string]: Move } = {
	Slash = { anim = "Slash", windup = 0.25, active = 0.1, recovery = 0.35, damage = 12 },
}

return Moves
```

```lua
-- server/CombatService.luau (excerpt): called from a validated, rate-limited Blink handler
local Moves = use "/shared/Moves"

local busyUntil: { [Player]: number } = {}

function mod.useMove(player: Player, name: string)
	local move = Moves[name]
	local now = os.clock()
	if not move or (busyUntil[player] or 0) > now then return end
	busyUntil[player] = now + move.windup + move.active + move.recovery
	task.delay(move.windup, function()
		-- re-check the attacker is alive and not stunned, then run the server's own hit query
	end)
end

function mod:playerRemoving(player: Player)
	busyUntil[player] = nil
end
```

```lua
-- client/MoveController.luau (excerpt), on input: play at once, stretched to the server's timing
local AnimController = use "./AnimController"
local Moves = use "/shared/Moves"

local move = Moves.Slash
local track = AnimController.play(move.anim)
if track and track.Length > 0 then
	track:AdjustSpeed(track.Length / (move.windup + move.active + move.recovery))
end
```
