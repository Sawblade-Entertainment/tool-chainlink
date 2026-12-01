# Procedural animation

Longer examples for `SKILL.md` §6. The timing rules there still apply: write `Transform` in `mod:step`, multiply onto the animated pose, skip frames where `animator.EvaluationThrottled` is true, and replicate inputs rather than poses.

1. Finding joints of either class
2. Head look-at, seen by everyone
3. IK: hands on a steering wheel
4. Bones and skinned meshes
5. Posing from a deterministic sim (fighters, rollback, replays)
6. Rigs with no Animator

## 1. Finding joints of either class

Upgraded R15 characters (`AvatarJointUpgrade`, the default for new experiences) use `AnimationConstraint`. Older places, R6 and models you build use `Motor6D`. Both have `Transform`. Find a joint by the part it moves rather than by class or name:

```lua
type Joint = Motor6D | AnimationConstraint

-- The joint that moves `part`. On an AnimationConstraint the moved part is Attachment1's parent
-- (its Part1 is only a read-only alias for that).
local function jointFor(model: Model, part: BasePart): Joint?
	for _, d in model:GetDescendants() do
		if d:IsA("AnimationConstraint") then
			if d.Attachment1 and d.Attachment1.Parent == part then return d end
		elseif d:IsA("Motor6D") then
			if d.Part1 == part then return d end
		end
	end
	return nil
end

-- Luau can't assign through a union, so branch; both classes have Transform
local function layer(joint: Joint, offset: CFrame)
	if joint:IsA("AnimationConstraint") then
		joint.Transform = offset * joint.Transform
	elseif joint:IsA("Motor6D") then
		joint.Transform = offset * joint.Transform
	end
end
```

Call `jointFor` once per rig and cache the result, not every frame. Don't write `C0`/`C1` on an AnimationConstraint, and don't move its `RigAttachment` CFrames: that breaks animation retargeting.

## 2. Head look-at, seen by everyone

The local client turns its own head every frame and sends the angle about 10 times a second. The server checks and relays it, and every client turns the other heads itself. The pose never crosses the network.

```blink
-- connection/Look.blink
option Casing = Camel
option ServerOutput = "../server/connection/Look.luau"
option ClientOutput = "../client/connection/Look.luau"
option RemoteScope = "LOOK" -- unique per .blink file: two files on the same scope error at load

event headLook { From: Client, Type: Unreliable, Call: SingleSync, Data: f16 }
event headLookOf { From: Server, Type: Unreliable, Call: SingleSync, Data: (Instance(Player)?, f16) }
```

Compile it after editing (`chnlk-blink`). Then the client:

```lua
-- client/HeadLookController.luau
local Players = use "Players"
local Look = use "./connection/Look"

local MAX_YAW = math.rad(70)
local SEND_EVERY = 0.1

type Joint = Motor6D | AnimationConstraint
type Rig = { neck: Joint, animator: Animator, root: BasePart }

local rigs: { [Player]: Rig } = {}
local yaws: { [Player]: number } = {} -- latest angle per other player
local sentAt = 0

-- jointFor and layer from section 1

local function attach(player: Player, character: Model)
	rigs[player] = nil
	local humanoid = character:WaitForChild("Humanoid") :: Humanoid
	local animator = humanoid:WaitForChild("Animator") :: Animator
	local head = character:WaitForChild("Head") :: BasePart
	local neck = jointFor(character, head)
	local root = humanoid.RootPart
	if neck and root and player.Character == character then
		rigs[player] = { neck = neck, animator = animator, root = root }
	end
end

local function track(player: Player)
	player.CharacterAdded:Connect(function(character) attach(player, character) end)
	player.CharacterRemoving:Connect(function() rigs[player] = nil end)
	if player.Character then
		task.spawn(attach, player, player.Character)
	end
end

local function turn(rig: Rig, yaw: number)
	if rig.animator.EvaluationThrottled then return end -- last frame's pose already has the turn
	layer(rig.neck, CFrame.Angles(0, yaw, 0))
end

function mod:step(_time: number, _dt: number)
	local me = Players.LocalPlayer
	for player, rig in rigs do
		if player == me then
			local dir = rig.root.CFrame:VectorToObjectSpace(workspace.CurrentCamera.CFrame.LookVector)
			local yaw = math.clamp(math.atan2(-dir.X, -dir.Z), -MAX_YAW, MAX_YAW)
			turn(rig, yaw)
			local now = os.clock()
			if now - sentAt >= SEND_EVERY then
				sentAt = now
				Look.headLook.fire(yaw)
			end
		elseif yaws[player] then
			turn(rig, yaws[player])
		end
	end
end

function mod:start()
	Look.headLookOf.on(function(player: Player?, yaw: number)
		if player then yaws[player] = yaw end
	end)
	Players.PlayerAdded:Connect(track)
	Players.PlayerRemoving:Connect(function(player)
		rigs[player] = nil
		yaws[player] = nil
	end)
	for _, player in Players:GetPlayers() do
		track(player)
	end
end
```

On the server, treat the angle like any client input (`chnlk-security`): drop NaN (`yaw ~= yaw`), clamp it to `±MAX_YAW`, rate-limit, then `Look.headLookOf.fireExcept(player, player, yaw)`. The joint's axes come from its rig frames: check the turn on the real character in Studio, and flip the sign or axis if the head turns the wrong way. To smooth remote heads between packets, ease `yaws[player]` toward each new value instead of snapping.

## 3. IK: hands on a steering wheel

`IKControl` solves a chain each frame toward a target. Parent it under the Humanoid or AnimationController. It is cosmetic, so each client creates it for every driver it can see.

```lua
-- client/DriverIkController.luau (excerpt)
local TweenService = use "TweenService"

local grips: { [Model]: { IKControl } } = {}

-- Call when a character sits in a car (Humanoid.SeatPart changed); `wheel` has LeftGrip/RightGrip Attachments
function mod.grip(character: Model, wheel: BasePart)
	local humanoid = character:FindFirstChildOfClass("Humanoid")
	if not humanoid or grips[character] then return end
	local controls = {}
	for _, side in { "Left", "Right" } do
		local target = wheel:FindFirstChild(side .. "Grip")
		local hand = character:FindFirstChild(side .. "Hand")
		local upperArm = character:FindFirstChild(side .. "UpperArm")
		if target and hand and upperArm then
			local ik = new "IKControl"
			ik.Type = Enum.IKControlType.Transform -- match the grip's position and rotation
			ik.ChainRoot = upperArm -- moves UpperArm, LowerArm and Hand
			ik.EndEffector = hand
			ik.Target = target -- an Attachment, so the wheel's rotation carries the hands
			ik.Weight = 0
			ik.Parent = humanoid
			TweenService:Create(ik, TweenInfo.new(0.2), { Weight = 1 }):Play()
			table.insert(controls, ik)
		end
	end
	grips[character] = controls
end

-- Call when they get out, the car streams out, or the character is removed
function mod.release(character: Model)
	local controls = grips[character]
	if not controls then return end
	for _, ik in controls do
		ik:Destroy()
	end
	grips[character] = nil
end
```

- `Type`: `Transform` (position and rotation), `Position`, `Rotation`, or `LookAt` (point an axis at the target: heads, turrets, aiming).
- Arms (hand to upper arm) and legs (foot to upper leg) bend sensibly without a `Pole`. Other chains need a `Pole` to choose the bend direction.
- Never use the character's root part as `ChainRoot`; the whole body swings.
- `Weight` 0 doesn't fully disable a control (smoothing and pole still act); set `Enabled = false`.
- `SmoothTime` (default 0.05 s) eases toward the target; 0 snaps.
- Several controls on one rig: `Priority` sets the solve order, and higher values are solved later, so they win.
- Foot placement: raycast down from each foot, put a target at the hit point and blend `Weight` by how grounded the character is.

## 4. Bones and skinned meshes

- A skinned `MeshPart` holds `Bone` instances. The model's Animator (under an AnimationController or Humanoid) animates bones by name, as it does joints, so the clip must be authored on the same skeleton.
- `Bone.Transform` is the procedural hook, with the same timing and layering rules as joint `Transform`.
- Bones aren't replicated or serialized. Every client poses its own copy, while animations still replicate through the Animator.
- `IKControl.EndEffector` can be a Bone.
- Import rigged meshes with Studio's 3D Importer, which keeps the skeleton. `chainlink assets` uploads `.fbx`/`.glb` as a Model.
- Each bone is evaluated every frame on every animated rig. Keep counts to what visibly deforms, especially for crowds.

## 5. Posing from a deterministic sim (fighters, rollback, replays)

When gameplay runs as a fixed-tick simulation (frame data, rollback netcode, replays), the pose has to be a function of sim state, so a rollback or resync redraws the right frame. The Animator runs on its own clock and can't be rewound with the sim. There are two ways to do this:

1. **Scrub authored clips.** Load each move's track once, `Play()` it, then `AdjustSpeed(0)`. Each `step`, set `track.TimePosition = stateFrame / TICK_RATE` on the current move's track, and swap weights when the move changes. Use this when animators work in the Animation Editor.
2. **Pose in code.** Keep keyframes as data (angles per channel per frame), interpolate by state frame, and write `Bone.Transform` or joint `Transform` each `step` with no Animator at all. Use this when moves come from frame-data tables, or limbs must stretch or swap sides with facing.

Either way:

- Hitboxes come from the sim's own data, never from where a limb happens to be drawn.
- Don't rely on markers while scrubbing. Fire sounds and VFX from sim events (move started, hit confirmed) so a rollback can cancel or replay them.
- Set `Animator.PreferLodEnabled = false` on the fighters so distance or frame-budget throttling never drops their frames.

## 6. Rigs with no Animator

- Without an Animator nothing overwrites `Transform`, and it still applies after `step`. Set it absolutely (no multiply): a turret's yaw, a car's steering wheel, spinning wheels.
- For mechanisms that must push or be pushed by physics, use constraints (a `HingeConstraint` servo or motor) instead of `Transform`.
- A slow one-off motion (a door, a lid) can tween an attribute and apply it in `step`. Don't tween `C0` on a rig that also animates.
