# Text filtering: more patterns

Code and patterns for section 1 of `SKILL.md`. Later sections build on the `PlayerTextService` (`claim`, `clean`, `forEveryone`) below. Source pages: `ui/text-filtering`, `chat/guidelines`, `ui/temporary-limits`, and the `TextService` and `TextFilterResult` API pages.

## PlayerTextService and a sign

The steps of `SKILL.md` section 1, in order, for a sign on the player's plot: Blink definitions, a reusable `PlayerTextService`, and the `SignService` handler that uses it.

```blink
-- connection/Signs.blink
option Casing = Camel
option RemoteScope = "SIGNS"
option ServerOutput = "../server/connection/Signs.luau"
option ClientOutput = "../client/connection/Signs.luau"

event setSignText { From: Client, Type: Reliable, Call: SingleAsync, Data: string(1..100) }
event signCooldown { From: Server, Type: Reliable, Call: SingleAsync, Data: u8(1..60) }
```

```lua
-- server/PlayerTextService.luau
local TextService = use "TextService"

local COOLDOWN = 60 -- Roblox's rule for player text that others can see
-- By UserId, not Player: a player who leaves and rejoins keeps their slot.
local lastSubmit: { [number]: { [string]: number } } = {}

-- Claims the player's slot for a kind of surface ("sign", "petName").
-- All signs share one key, so a player can't rotate between them to talk.
-- Returns 0 when claimed, otherwise the whole seconds left.
function mod.claim(player: Player, surface: string): number
	local bySurface = lastSubmit[player.UserId]
	if not bySurface then
		bySurface = {}
		lastSubmit[player.UserId] = bySurface
	end
	local now = os.clock()
	local last = bySurface[surface]
	if last and now - last < COOLDOWN then
		return math.ceil(COOLDOWN - (now - last))
	end
	bySurface[surface] = now
	return 0
end

-- Cleaned text, or nil when there is nothing valid to show.
function mod.clean(text: string, maxChars: number): string?
	if utf8.len(text) == nil then
		return nil -- invalid UTF-8
	end
	local cleaned = string.gsub(text, "%c", " ")
	cleaned = string.match(cleaned, "^%s*(.-)%s*$") or ""
	local length = utf8.len(cleaned)
	if cleaned == "" or not length or length > maxChars then
		return nil
	end
	return cleaned
end

-- Filtered for every viewer, now and after the author leaves. nil = failed.
function mod.forEveryone(player: Player, text: string): string?
	local ok, result = pcall(function()
		local filtered = TextService:FilterStringAsync(text, player.UserId, Enum.TextFilterContext.PublicChat)
		return filtered:GetNonChatStringForBroadcastAsync()
	end)
	if not ok then
		warn("text filter failed", player.UserId, result)
		return nil
	end
	return result
end

local function forgetExpired(userId: number)
	local bySurface = lastSubmit[userId]
	if not bySurface then return end
	local now = os.clock()
	for surface, last in bySurface do
		if now - last >= COOLDOWN then
			bySurface[surface] = nil
		end
	end
	if next(bySurface) == nil then
		lastSubmit[userId] = nil
	end
end

function mod:playerRemoving(player: Player)
	task.delay(COOLDOWN, forgetExpired, player.UserId) -- keep live slots through a rejoin
end
```

```lua
-- server/SignService.luau
local Signs = use "./connection/Signs"
local PlayerText = use "./PlayerTextService"
local PolicyRules = use "./PolicyRulesService" -- SKILL.md section 3
local Plots = use "./PlotService" -- this game's module: who owns which sign, saving

function mod:start()
	Signs.setSignText.on(function(player: Player, text: string)
		local label = Plots.signLabelOf(player) -- looked up on the server, never sent by the client
		if not label then return end
		if not PolicyRules.get(player).contentSharing then return end -- the client hides the edit button too
		local cleaned = PlayerText.clean(text, 100)
		if not cleaned then return end
		local wait = PlayerText.claim(player, "sign")
		if wait > 0 then
			Signs.signCooldown.fire(player, wait)
			return
		end
		local shown = PlayerText.forEveryone(player, cleaned)
		if not shown then return end -- keep the old text
		label.Text = shown -- replicates to everyone, so the broadcast string
		Plots.saveSign(player, { raw = cleaned, shown = shown })
	end)
end
```

## Per-viewer strings

`GetNonChatStringForUserAsync(viewerUserId)` filters for that viewer's age and settings, so older players see less redaction. It needs the `TextFilterResult`, which needs the author in this server, and each viewer must get their own string. Use it for text drawn in each player's own UI (a pet name in a list, a nameplate rendered by the client), never for a label on a replicated instance.

```blink
-- connection/Pets.blink
option Casing = Camel
option RemoteScope = "PETS"
option ServerOutput = "../server/connection/Pets.luau"
option ClientOutput = "../client/connection/Pets.luau"

-- owner's UserId (not an Instance, so a player who left can't break the packet), name
event petName { From: Server, Type: Reliable, Call: SingleAsync, Data: (f64, string(..40)) }
```

```lua
-- server/PetNameService.luau
local Players = use "Players"
local TextService = use "TextService"
local Pets = use "./connection/Pets"

-- One live result per author, only while they are in this server.
local results: { [Player]: TextFilterResult } = {}

local function sendName(owner: Player, viewer: Player)
	local result = results[owner]
	if not result then return end
	local ok, text = pcall(result.GetNonChatStringForUserAsync, result, viewer.UserId)
	if ok then
		Pets.petName.fire(viewer, owner.UserId, text)
	end -- on failure this viewer just doesn't see the name
end

-- Call after the IsContentSharingAllowed check, PlayerText.clean and PlayerText.claim(owner, "petName").
function mod.setName(owner: Player, cleaned: string)
	local ok, result = pcall(TextService.FilterStringAsync, TextService, cleaned, owner.UserId, Enum.TextFilterContext.PublicChat)
	if not ok then return end
	results[owner] = result
	for _, viewer in Players:GetPlayers() do
		task.spawn(sendName, owner, viewer) -- each call yields; don't make viewers wait on each other
	end
end

function mod:playerAdded(viewer: Player)
	for owner in results do
		task.spawn(sendName, owner, viewer)
	end
end

function mod:playerRemoving(player: Player)
	results[player] = nil -- the result is useless once its author has left
end
```

If the name must still show after the owner leaves (their pet stays on a plot), switch that pet to the stored broadcast copy.

## Saved text

Save `{ raw: string, shown: string }`, where `shown` is the broadcast string. Wherever the project loads player data (`chnlk-data`), re-filter the author's saved text on join:

```lua
-- after the player's profile loads
function mod.refilterSaved(player: Player, saved: { raw: string, shown: string })
	local shown = PlayerText.forEveryone(player, saved.raw)
	if shown then
		saved.shown = shown
	end -- on failure keep the old copy: it passed the filter when it was saved
end
```

- Other players (in this server, other servers, leaderboards, visits to an offline player's plot) only ever get `shown`.
- The author's own edit box may show `raw`: text visible only to its author needs no filter.
- Content that holds many strings (a build with signs, a saved drawing's title) saves each string's pair, not one blob filtered as a whole and then split.

## Text that didn't come from a player

`FilterStringAsync` needs the user id of a player in this server.

- Random letters or syllables can form real words: filter them under the id of the player who triggered them, broadcast if others see them. Building names from whole words in a curated list avoids the call.
- Text from HTTP APIs or a generative AI model is outside your control: filter it under the id of the player who asked for it, before it reaches any client. If the call fails, show a fallback line.
- Roblox-provided strings (usernames, display names, `GetProductInfo` names, group names) are already moderated.

## Rich text

Filtering doesn't touch markup. A player who writes `<font size="200">` into a `RichText` label, or into a chat system message (the default chat window renders rich text), controls how it draws. Keep `RichText` off on labels that show player text, or escape it first:

```lua
-- shared/RichText.luau
local ESCAPES = { ["&"] = "&amp;", ["<"] = "&lt;", [">"] = "&gt;", ['"'] = "&quot;", ["'"] = "&apos;" }

return {
	escape = function(text: string): string
		return (string.gsub(text, "[&<>\"']", ESCAPES))
	end,
}
```

Escape after filtering, at display time, so the stored text stays plain.

## The one-minute rule, in detail

- It applies to every surface where player text reaches other players: signs, notes, boards, names, bios, plates, trade-window notes, comments, command arguments, admin tools used by non-developers.
- Comments must not support replies; a reply thread is a conversation and has to be chat.
- Enforce it on the server. A client-side timer is only for showing "wait 42 s".
- Key the cooldown by kind of surface, not by instance, so ten signs don't become ten messages a minute.
- Key it by `UserId` and keep it until it expires after the player leaves. Roblox's own sample clears it on leave, which lets a player reset it by rejoining. Slots are per server; a surface shared across servers (a global board) needs the slot in `MemoryStoreService` instead.
- If the game is already limited: find every such surface (search for `FilterStringAsync`, `FilterStringForBroadcast`, `FilterStringForPlayerAsync`), move conversation-like features into `TextChatService`, rate-limit or remove the rest, and publish a new version of the root place. Roblox lifts the limit within 24 hours of that publish.
