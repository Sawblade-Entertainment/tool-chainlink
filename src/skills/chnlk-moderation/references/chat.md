# TextChatService patterns

Builds on section 2 of `SKILL.md`. Source pages: `chat/in-experience-text-chat`, `chat/guidelines`, `chat/platform-integrated-chat`, `chat/examples/custom-text-chat-commands`, `chat/cross-server-chat`, `chat/quick-words`, and the `TextChatService`, `TextChannel` and `TextChatCommand` API pages. Callbacks below must not yield.

## A custom channel (guild, faction, party)

```lua
-- server/GuildChatService.luau
local TextChatService = use "TextChatService"

local function channelFor(guildId: string): TextChannel
	local name = `Guild_{guildId}` -- names must be unique among channels
	local existing = TextChatService:FindFirstChild(name)
	if existing and existing:IsA("TextChannel") then
		return existing
	end
	local channel = new "TextChannel"
	channel.Name = name
	channel.Parent = TextChatService
	return channel
end

-- false when the player has chat off: don't show them a guild chat tab.
function mod.join(player: Player, guildId: string): boolean
	local channel = channelFor(guildId)
	local ok, source = pcall(function()
		return channel:AddUserAsync(player.UserId)
	end)
	return ok and source ~= nil
end

function mod.leave(player: Player, guildId: string)
	local channel = TextChatService:FindFirstChild(`Guild_{guildId}`)
	if not channel then return end
	for _, child in channel:GetChildren() do
		if child:IsA("TextSource") and child.UserId == player.UserId then
			child:Destroy()
		end
	end
end
```

Destroy a channel when its last member leaves.

## A private channel a player opens (whisper, party DM)

Player-initiated, closed channels must carry the requester so Roblox applies direct-chat permissions to every message.

```lua
-- server/PrivateChatService.luau
local TextChatService = use "TextChatService"
local HttpService = use "HttpService"

function mod.open(requester: Player, others: { Player }): TextChannel?
	local ids = {}
	for _, other in others do
		table.insert(ids, other.UserId)
	end
	local ok, allowed = pcall(function()
		return TextChatService:CanUsersDirectChatAsync(requester.UserId, ids)
	end)
	if not ok or #allowed == 0 then
		return nil -- tell the requester it isn't available, without saying why
	end
	local channel = new "TextChannel"
	channel.Name = `Private_{HttpService:GenerateGUID(false)}`
	channel.Parent = TextChatService
	channel:SetDirectChatRequester(requester) -- adds the requester as a TextSource
	for _, userId in allowed do
		channel:AddUserAsync(userId)
	end
	return channel
end
```

## Proximity chat

`ShouldDeliverCallback` is server-only and runs once per possible receiver. The sender always sees their own message.

```lua
-- server/ProximityChatService.luau
local TextChatService = use "TextChatService"
local Players = use "Players"

local RANGE = 60 -- studs

local function rootOf(userId: number): BasePart?
	local player = Players:GetPlayerByUserId(userId)
	local character = player and player.Character
	local root = character and character:FindFirstChild("HumanoidRootPart")
	return if root and root:IsA("BasePart") then root else nil
end

function mod:start()
	local general = TextChatService:WaitForChild("TextChannels"):WaitForChild("RBXGeneral") :: TextChannel
	general.ShouldDeliverCallback = function(message: TextChatMessage, receiver: TextSource): boolean
		local sender = message.TextSource
		if not sender then return true end
		local a, b = rootOf(sender.UserId), rootOf(receiver.UserId)
		return a ~= nil and b ~= nil and (a.Position - b.Position).Magnitude <= RANGE
	end
end
```

Team chat needs no code: the default channels include team channels when `Teams` exist.

## Commands

Create commands in `init` so they exist before anyone chats. `Triggered` fires on the sender's client and on the server; trust only the server. By default a matching message isn't shown to other players and `unfilteredText` is the whole message, alias included. The docs mention a newer `DeliverMessage` property that changes both; it isn't in the property list or luau-lsp's types yet, so check before relying on it.

```blink
-- connection/Announce.blink
option Casing = Camel
option RemoteScope = "ANNOUNCE"
option ServerOutput = "../server/connection/Announce.luau"
option ClientOutput = "../client/connection/Announce.luau"

event announcement { From: Server, Type: Reliable, Call: SingleAsync, Data: string(..200) }
event rareHatch { From: Server, Type: Reliable, Call: SingleAsync, Data: (f64, u16) } -- userId, petId
```

```lua
-- server/AnnounceCommandService.luau
local TextChatService = use "TextChatService"
local Players = use "Players"
local Announce = use "./connection/Announce"
local PlayerText = use "./PlayerTextService" -- references/text-filtering.md

local ADMINS: { [number]: true } = { [1234567] = true } -- server-only, never in ReplicatedStorage

function mod:init()
	local command = new "TextChatCommand"
	command.Name = "AnnounceCommand"
	command.PrimaryAlias = "/announce"
	command.AutocompleteVisible = false -- don't advertise admin commands
	command.Parent = TextChatService
	command.Triggered:Connect(function(source: TextSource, unfilteredText: string)
		local player = Players:GetPlayerByUserId(source.UserId)
		if not player or not ADMINS[player.UserId] then return end
		local body = string.match(unfilteredText, "^%S+%s+(.+)$") -- drop the alias
		local cleaned = body and PlayerText.clean(body, 200)
		if not cleaned then return end
		task.spawn(function()
			-- one-way text from a real admin counts as developer text; filtering it anyway
			-- costs little and covers a compromised or careless admin account
			local shown = PlayerText.forEveryone(player, cleaned)
			if shown then
				Announce.announcement.fireAll(shown)
			end
		end)
	end)
end
```

Players with "admin" in a private server are ordinary players: their commands that set visible text follow section 1 in full, including the one-minute limit.

## System messages

`DisplaySystemMessage` runs on the client, shows to that client only, and isn't filtered or localized. Prefer structured events, so no player text is involved:

```lua
-- client/AnnouncementController.luau
local TextChatService = use "TextChatService"
local Players = use "Players"
local Announce = use "./connection/Announce"
local RichText = use "/shared/RichText"

function mod:start()
	local system = TextChatService:WaitForChild("TextChannels"):WaitForChild("RBXSystem") :: TextChannel
	Announce.announcement.on(function(text: string)
		system:DisplaySystemMessage(`[Announcement] {RichText.escape(text)}`, "announcement")
	end)
	Announce.rareHatch.on(function(userId: number, petId: number) -- structured: built here, nothing to filter
		local player = Players:GetPlayerByUserId(userId)
		if player then
			system:DisplaySystemMessage(`{player.DisplayName} hatched a rare pet!`, "rareHatch")
		end
	end)
end
```

The default chat window renders rich text, hence `RichText.escape` (see `text-filtering.md`).

## Who can chat

- Client, local player only: `TextChatService:CanUserChatAsync(Players.LocalPlayer.UserId)` to hide chat buttons.
- Server: `CanUsersChatAsync(from, to)` before features that put two players' messages together; `CanUsersDirectChatAsync` before private channels (above).
- Matchmaking: `GetChatGroupsAsync(players)` returns chat-compatible groups, cheaper than pairwise checks. Enable Chat & Voice Groups APIs in Experience Settings ⟩ Communication; in Studio it only works in Team Test. Don't store the group ids after the player leaves.

## Custom chat UI and platform-integrated chat

`PlatformIntegratedChat` is set on `TextChatService` in Studio (not from scripts) and becomes required in May 2027. Build custom chat so it already works with it on:

| Instead of | Use |
|---|---|
| A UI that reads `TextChatMessage.Text` and draws messages | A `TextChannelWindow` (in a `ScreenGui` or `SurfaceGui`) with `Target` set to the channel; one window per channel. Vide can create it (`chnlk-vide`) |
| Chat-parsed commands (`Player.Chatted`, `MessageReceived`, `OnIncomingMessage` reading text) | `TextChatCommand` |
| `TextChatMessage.PrefixText` tags | Not supported; leave it off until Roblox adds a replacement |
| Preset chat wheels calling `SendAsync` | Quick Words (Creator Hub ⟩ Configure ⟩ Chat ⟩ Quick Words): up to 3 categories of 3–10 English phrases under 25 characters, reviewed by Roblox, translated automatically |
| Logging chat for moderation | Not possible; moderators use read-only chat and players use Roblox's reporting |

To keep a custom channel out of the default window, set `ChatWindowConfiguration.TextChannelDisplayMode` to `DefaultTextChannels` in Studio and give the channel its own `TextChannelWindow`.

Cross-server chat (the Global tab) is on by default, off in private servers, and toggled in Creator Hub ⟩ Audience ⟩ Communication Settings.
