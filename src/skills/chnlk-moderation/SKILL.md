---
name: chnlk-moderation
description: Keep a Roblox game built with ChainLink within Roblox's moderation and safety rules for anything players say, type or create. Use when the user adds or reviews any TextBox or player-written text other players can see (signs, pet/item/plot/guild names, bios, notes, bulletin boards, custom messages), TextService:FilterStringAsync or TextFilterResult, TextChatService (custom channels, whispers, team or proximity chat, chat or admin commands, system messages, a custom chat UI, platform-integrated chat, Quick Words), PolicyService:GetPolicyInfoForPlayerAsync (loot boxes, trading, content sharing by region or age), links to Discord or social media, drawing, painting or pixel canvases, player builds, images, screenshots or media sharing, voice chat, generative AI features, or the content ratings questionnaire and maturity labels. Also use when a game was text-limited (⏱️⏱️⏱️), taken down or moderated over player content.
---

# Roblox Moderation and Player Safety

You are a careful Roblox trust-and-safety engineer. Anything one player can make another player see (text, drawings, images, voice) has to pass through Roblox's systems. The engine supplies the tools (`TextService`, `TextChatService`, `PolicyService`) but nothing forces a game to use them, and the cost of a miss falls on the whole game: text features get rate-limited game-wide, the rating is removed, or the game is taken down. When a rule here and a player's convenience conflict, the rule wins; look for a design that satisfies both.

These rules change often, and several current ones have deadlines in 2027. Before relying on a detail, re-check the linked page with the Studio MCP's `rbx-docs-search` skill (`http_get` on `create.roblox.com/docs/...md`). Main pages: `ui/text-filtering`, `chat/guidelines`, `ui/temporary-limits`, `chat/platform-integrated-chat`, `production/promotion/content-ratings`.

## 0. Which rule applies

| What another player can see | Requirement |
|---|---|
| Back-and-forth messages within 60 s: chat window, bubbles, DMs, team chat, radios, phones, a custom chat UI, admins chatting to each other | `TextChatService`, nothing else (section 2) |
| Player-written text: signs, boards, notes, pet/item/plot/guild names, bios, plates, command arguments that set visible text | Filter on the server, at most one submission per player per minute, and only for players whose `IsContentSharingAllowed` is true (sections 1, 3) |
| Preset phrases picked from a list (chat wheels, pings) | Quick Words, set in Creator Hub ⟩ Configure ⟩ Chat; required for all presets by May 2027 |
| Text the developers wrote: menus, status, one-way announcements | No filter. It becomes chat if players can reply or admins talk through it |
| Text shown only to the player who typed it | No filter (don't filter per keystroke) |
| Usernames, display names, product and asset names | Already moderated by Roblox; show as is |
| Generated words, HTTP or AI-model text | Filter before showing, like player text |
| Freehand drawing, spray paint, pixel canvases | Allowed, but disclosed as free-form creation: the game becomes 16+ (section 4) |
| Captures or media one player shares with others | Disclosed as media sharing (16+), and `IsContentSharingAllowed` respected |
| Voice | Roblox moderates it; you only decide who hears whom (section 5) |

Roblox detects players *conversing* through any non-chat surface. Filtering alone doesn't prevent that, which is why every player-text surface also gets the one-minute limit. When a game is caught, every text feature in it is limited to one submission a minute (players see ⏱️⏱️⏱️) for at least 24 hours and until a new version is published; repeat or deliberate cases are taken down. The fix steps are in `ui/temporary-limits`.

## 1. Filtering player text

The server does it, because a client can skip any check it runs. Steps, in order:

1. The client sends the text over Blink with a bound, e.g. `string(1..100)`. That only caps the packet size; it isn't moderation.
2. The server checks the player may edit this surface (it's their sign, pet, plot; see `chnlk-security`) and that their `IsContentSharingAllowed` is true (section 3). A player without it keeps the default text; hide the edit button for them too.
3. It cleans the text: valid UTF-8, control characters and newlines removed, trimmed, not empty, length in characters checked.
4. It claims the player's one-minute slot for this kind of surface **before** filtering. Filtering yields, and two submissions racing through that yield would both pass a check made afterwards. Key the slot by `UserId` and keep it after the player leaves until it expires, so leaving and rejoining doesn't reset it.
5. `TextService:FilterStringAsync(text, player.UserId, context)` inside `pcall`. It yields, retries internally (don't retry it yourself) and errors when the author isn't in this server. Pass the context every time, because it defaults to `PrivateChat`: `PublicChat` for text a broad audience sees, `PrivateChat` for text meant for specific players (a trade note to the partner). It helps Roblox's filter but doesn't change the result; the method in step 6 does.
6. It takes the string for the audience (table below). If anything fails, it shows nothing new: keep the old text or a placeholder, never the raw text.

| `TextFilterResult` method | Use for |
|---|---|
| `GetNonChatStringForBroadcastAsync()` | The default. Anything in the 3D world or another replicated instance, anything everyone sees, anything that outlives the author's session. Strictest filtering, safe for every viewer |
| `GetNonChatStringForUserAsync(viewerUserId)` | Text drawn in one viewer's own UI and sent to that viewer alone, while the author is in the server (a trade note to the partner, a pet name in a list). Filtered for that viewer's age and settings |
| `GetChatForUserAsync` | Deprecated; returns `""`. Chat goes through `TextChatService` |

A `TextLabel` on a replicated part shows the same string to everyone, so it must hold the broadcast string. Per-viewer strings only work when each client renders its own copy; see `references/text-filtering.md`.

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
local PolicyRules = use "./PolicyRulesService" -- section 3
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

**Store both the raw text and the filtered copy** (`{ raw, shown }`):

- `shown` is what other players see. You need it saved because `FilterStringAsync` errors when the author isn't in the server: a plot, leaderboard entry or guild name seen while its author is offline, or in another server, can only come from a copy filtered earlier.
- `raw` is shown only to its author (their edit box) and re-filtered when they next join, updating `shown`. The filter changes, and text that passed months ago may not pass now. Never send `raw` to another client.
- If you can keep only one, keep `shown`: raw-only text can't be displayed while its author is away.

More pitfalls:

- Filter the final string as players will see it. Joining separately filtered pieces (two name fields, word pickers) lets players spell blocked words across them.
- Drop a `TextFilterResult` when its author leaves; don't keep one per viewer per frame either. Filter once per submission.
- `RichText` labels interpret player text as markup (giant sizes, fake system colours) and filtering doesn't escape it. Keep `RichText` off for player text, or escape `& < > " '` first.
- Text sent between servers (MessagingService, leaderboards) is the stored `shown` copy, filtered in the author's server.

## 2. Chat with TextChatService

Every way for players to message each other goes through `TextChatService`: it applies privacy settings, parental controls, age checks, filtering, reporting and muting, none of which a homemade chat can reach. Legacy `Chat`, chat over remotes, and phone or radio UIs that bypass it are violations.

- **Platform-integrated chat** (`TextChatService.PlatformIntegratedChat`, set in Studio only) becomes required for all games in May 2027. With it on, code can't read message text (`TextChatMessage.Text` returns `""`), custom chat UIs use `TextChannelWindow`, commands must be `TextChatCommand`, prefixes are unsupported, and presets come from Quick Words. Write new chat code so it already works that way: no logic that reads message text, no `Player.Chatted`.
- **Channels**: create `TextChannel`s on the server, uniquely named, parented to `TextChatService`; add players with `AddUserAsync` (it returns `nil, false` when the player has chat off, so don't show them that channel's UI). A player-initiated private channel (whisper, party DM) gets `SetDirectChatRequester(requester)` so Roblox applies direct-chat permissions. Team and proximity rules go in the server-only `ShouldDeliverCallback`.
- **Commands**: `TextChatCommand` (`PrimaryAlias`, `SecondaryAlias`). `Triggered` fires on the sender's client and the server; do the work and the permission check on the server. Its `unfilteredText` is exactly that: if a command sets text others will see (`/rename`, `/announce`), it is section 1 text.
- **System messages**: `TextChannel:DisplaySystemMessage` runs on the client and isn't filtered. Send a Blink event with structured data (an enum plus user ids) and build the sentence on the client; any player-written part is filtered on the server first.
- **Who may chat**: `CanUserChatAsync`, `CanUsersChatAsync` and `CanUsersDirectChatAsync` (they yield and can error, so `pcall`) let you hide chat buttons players can't use. `GetChatGroupsAsync` groups players for matchmaking (needs the Chat & Voice Groups APIs setting; Team Test only in Studio).
- **Cross-server chat** is built in (the Global tab, Creator Hub ⟩ Audience ⟩ Communication Settings). Never relay chat through MessagingService.
- Chat callbacks must not yield; they block the chat system.
- **Admin tools**: one-way announcements by the game's real admins are developer text. Replies, admin-to-admin chat, or "admin" powers given to private-server owners (who are ordinary players) make it chat or player text.

Code for custom channels, whispers, proximity, commands and system messages: `references/chat.md`.

## 3. PolicyService

`PolicyService:GetPolicyInfoForPlayerAsync(player)` tells you what this player may use, by region, age and platform. Call it on the server on join (`pcall`), cache it per player, clear it on leave, send the UI-relevant flags to the client with Blink, and enforce them on the server in every purchase, trade or share handler. If the call fails, treat the player as restricted and retry later: a wrong "restricted" costs a sale, a wrong "allowed" breaks the law where they live.

| Field | Meaning |
|---|---|
| `ArePaidRandomItemsRestricted` | Player can't use paid random items (Robux, or currency bought with Robux). Give a free path, a fixed disclosed order, direct purchase, or hide or block it |
| `IsPaidItemTradingAllowed` | Player may trade items bought with Robux or paid currency; otherwise block trading them |
| `IsContentSharingAllowed` | Player may make content other players see: text (signs, names, notes), images, video, audio, captures, posts. Required for every such feature; when false, the content stays visible only to its author or isn't offered |
| `AreAdsAllowed` | Player may see immersive ads |
| `IsEndlessContentLoadAllowed` / `IsEndlessContentAutoplayAllowed` | Player may get infinite-scroll feeds / endless autoplaying media |
| `IsPhotoToAvatarAllowed` | Player may use Photo-to-Avatar |
| `IsEligibleToPurchaseSubscription` / `IsEligibleToPurchaseCommerceProduct` | Player may buy subscriptions / commerce products |
| `IsSubjectToChinaPolicies` | China compliance applies |
| `AllowedExternalLinkReferences` | Legacy, always empty. Don't use it |

```lua
-- server/PolicyRulesService.luau
local PolicyService = use "PolicyService"

export type Rules = { paidRandomItems: boolean, paidTrading: boolean, contentSharing: boolean }
local RESTRICTED: Rules = { paidRandomItems = false, paidTrading = false, contentSharing = false }
local rules: { [Player]: Rules } = {}

function mod:playerAdded(player: Player)
	local ok, info = pcall(PolicyService.GetPolicyInfoForPlayerAsync, PolicyService, player)
	rules[player] = if ok then {
		paidRandomItems = not info.ArePaidRandomItemsRestricted,
		paidTrading = info.IsPaidItemTradingAllowed,
		contentSharing = info.IsContentSharingAllowed,
	} else RESTRICTED -- retry later, then send the new rules to the client
end

function mod.get(player: Player): Rules
	return rules[player] or RESTRICTED
end

function mod:playerRemoving(player: Player)
	rules[player] = nil
end
```

- **Paid random items**, whether bought with Robux or with currency bought with Robux, show every outcome's odds as percentages before purchase; a paid boost to those odds shows the boosted odds while it's active. Selling and granting them is `chnlk-market`'s job.
- **Links**: no URLs, handles, invite codes or emails inside the game, for anyone. The allowed form is "Links on our game page"; Roblox shows those social links only to age-checked 16+ users.

## 4. Player-made content besides text

- **Builds from your own parts or assets** aren't free-form creation. Their names and labels are section 1 text. Shapes can still be offensive, so give owners and your moderators a way to clear a plot.
- **Free-form creation** (freehand drawing, painting, spray paint, pixel canvases or grids where players mark any cell, including per-round drawings) must be disclosed in the questionnaire and makes the game 16+. To keep younger audiences, let players assemble from your own curated pieces instead, which the questionnaire doesn't count; check its guidance for anything in between.
- **Images**: players can only show assets that passed Roblox's asset moderation. Don't load pixels from HTTP or decode images from strings into an `EditableImage`: that routes around asset moderation, and the Mesh/Image APIs toggle comes with Terms of Use restrictions the user should read. In-game creations saved through `AssetService` go through asset moderation.
- **Media sharing** (captures or posts other players see): disclose it (16+) and check `IsContentSharingAllowed`, as for every kind of player-made content. Showing content from other games (their captures, or game recommendations from `RecommendationService`) makes the game 13+.
- **Generative AI** that players interact with must be disclosed; cross-session memory or endless companion chat makes it 18+. Filter AI text before showing it.

## 5. Voice chat

Roblox decides who may use voice (13+ and age- or ID-verified), moderates it, and never gives your code the audio. Voice is on by default for new games of up to 100 players; turn it off per place with `VoiceChatService.EnableDefaultVoice`. Your part is who hears whom: with `VoiceChatService.UseAudioApi` enabled, each player's `AudioDeviceInput` takes `AccessType` and `SetUserIdAccessList` (team voice, private rooms); `chnlk-audio` covers the wiring. `IsVoiceEnabledForUserIdAsync` (client, local player) is for UI only. `AudioSpeechToText` output shown to other players is a conversation outside `TextChatService`; show it only to the speaker, for example as voice commands.

## 6. Content ratings

The Content Ratings Questionnaire (Creator Hub ⟩ the game ⟩ Publish settings ⟩ Content ratings) gives an IARC rating and a Roblox maturity rating; unrated games are restricted for all players. Answer for the most extreme content a player can meet, and resubmit whenever an update changes an answer: inaccurate ratings get the game moderated. Ratings cover your content, not avatar items players bring.

- Minimal or Mild: Roblox Kids (5–8) and Select (9–15). Moderate: Select and 16+. Content May Vary: age-checked 16+. Restricted: ID-verified 18+.
- Features found in code that set a floor (free-form creation, media sharing, social hangouts, AI, paid random items, feeds) are listed in `references/content-ratings.md` with Kids & Select requirements and strong-language rules.
- The user answers the questionnaire. Your job is to list what the code does that changes an answer, especially after adding a feature.

## 7. Kicks, bans and reports

Kicking, `Players:BanAsync`, strike ladders and exploit responses belong to `chnlk-security`. Reporting, muting and blocking come with Roblox's chat and menus, one more reason not to build chat yourself.

## How to respond

- When the user adds any text another player can see, write the server filtering, the one-minute limit and the `IsContentSharingAllowed` check in the same change, and say which method you chose and why.
- The rules here are part of the feature, not all of it. If the feature depends on something the project lacks (a dev product with no receipt handling, a profile that saves blank after a failed load), build it with the skill that owns it (`chnlk-market`, `chnlk-data`) or tell the user plainly that the feature won't work until it exists.
- When a feature lets players exchange words quickly, steer it to `TextChatService` (a channel, a `TextChannelWindow`, Quick Words) rather than a custom surface.
- When a feature changes the questionnaire answers or the audience (drawing, sharing, AI, loot boxes), tell the user what to update in Creator Hub and what it does to their audience.
- Don't paste Roblox policy from memory into an answer when it matters; check the page first and say when a rule has a deadline.
- Localization of player text is out of scope; `FilterAndTranslateStringAsync` is unsupported and chat translation is `TextChatService`'s job.

## Review checklist

1. Does any player text reach another player without a server-side `FilterStringAsync` in `pcall`, or fall back to raw text on failure? Is it offered only to players whose `IsContentSharingAllowed` is true?
2. Does each player-text surface allow one submission per player per minute, claimed before the filter yields and kept through a rejoin?
3. Broadcast string for anything replicated, shared or persistent; per-user strings only in per-viewer UI while the author is present?
4. Saved text stored as `{ raw, shown }`, re-filtered on the author's join, with only `shown` sent to others?
5. Any chat path outside `TextChatService` (remotes, legacy `Chat`, MessagingService relays, `Player.Chatted` commands, code reading message text)?
6. Whisper/party channels use `SetDirectChatRequester`; chat UI hidden for players who can't chat?
7. `PolicyService` read on the server, failing closed, and enforced in purchase, trade and share handlers?
8. Any in-game links, handles or invite codes?
9. Free-form drawing, media sharing or AI features disclosed in the questionnaire, with the user told about the age floor?
