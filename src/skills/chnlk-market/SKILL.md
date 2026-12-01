---
name: chnlk-market
description: Sell things for Robux in a ChainLink Roblox game with razormarket (vibeonline/razormarket), the package that owns MarketplaceService.ProcessReceipt. Use whenever the user adds or reviews developer products, game passes, experience subscriptions, purchase prompts, shop prices, granting a purchase into player data, Roblox Plus (formerly Premium) perks, Robux transfers, or asks why a purchase didn't grant or granted twice, even if they never say "razormarket". Covers RazorMarket.Configure/HandleProduct/HandleGamePass/HandleSubscription/Start in a MarketService, wiring IsAlreadyGranted and grants to the razordata profile, regional and Plus prices, policy rules and testing. Purchases cost real money: never grant one twice or lose one.
---

# Selling with razormarket

A bug here either takes a player's Robux and gives nothing, or gives the item twice. Both are worse than a crash, so favour the boring, correct path: the server grants, razormarket decides when a receipt is done, and the grant is saved before anyone is told it worked.

razormarket (`vibeonline/razormarket`, source `Sawblade-Entertainment/pkg-razor-market`, docs https://sawblade-entertainment.github.io/pkg-razor-market/) is the **single owner of `MarketplaceService.ProcessReceipt`**. It claims each `PurchaseId` in a DataStore ledger before your handler runs, retries every Roblox call, and waits for in-flight receipts at shutdown. This skill describes v0.1.2. For another version pinned in `chain.toml`, read the installed source in `~/.chainlink/packages/vibeonline_razormarket/<version>/src/init.luau` before relying on an API here.

If the project has no razormarket yet, add it (`chainlink add vibeonline/razormarket@0.1.2 --package`, then `chainlink install`). If it already hand-rolls `ProcessReceipt`, ask before migrating: the switch changes who owns receipts, and both can't be live at once.

## Ground rules

- **razormarket is the only receipt handler.** Never assign `MarketplaceService.ProcessReceipt` (the last assignment wins, silently replacing razormarket's), and never call `MarketplaceService:BindReceiptHandler(Enum.ReceiptType.DeveloperProduct, ...)`: a bound handler takes precedence over `ProcessReceipt`, so it would take receipts away from razormarket and its ledger.
- **The server alone grants.** Clients may prompt a purchase; they never say what was bought. `PromptProductPurchaseFinished` and `PromptGamePassPurchaseFinished` only report that a prompt closed: use them for analytics or to release a hold, never to grant.
- **Ids live in one config module** (`shared/Products.luau`: `{ coins100 = 123456, vip = 987654 }`), not scattered through scripts.
- **Prices are never hardcoded.** With regional pricing and the Roblox Plus discount, players pay different amounts for the same item; read the price at runtime (below).
- **Creating passes, products and subscriptions** (name, price, on sale) happens in the Creator Dashboard, or through Open Cloud with the Studio MCP's `rbx-open-cloud-usage` skill. This skill covers the game code that sells and grants them.

## Wiring it into ChainLink

One server Service configures razormarket and starts it. `use "razormarket"` returns the same module to every server script, so other Services can register their own products, passes and subscriptions in their `init`.

```lua
-- server/MarketService.luau
local RunService = use "RunService"
local RazorMarket = use "razormarket"
local Products = use "/shared/Products"
local Data = use "./DataService"

function mod:init()
	RazorMarket.Configure({
		-- The profile is the source of truth: razormarket asks it before running a handler.
		IsAlreadyGranted = Data.hasPurchase,
		-- Studio play tests usually lack DataStore access; live servers are never Studio.
		UseLedger = not RunService:IsStudio(),
	})

	RazorMarket.HandleProduct(Products.coins100, function(player, receipt)
		return Data.grantPurchase(player, receipt.PurchaseId, function(data)
			data.coins += 100
		end)
	end)
end

function mod:start()
	-- Every Service's init has run by now, so every handler is registered.
	RazorMarket.Start()
end
```

Why this split: ChainLink runs every `init` before any `start`, so registering in `init` and calling `Start()` in `start` means razormarket owns `ProcessReceipt` with all handlers in place. `Configure` asserts after `Start()`. A handler registered later still works, but a receipt that arrives first finds no handler and is left for Roblox to deliver again.

`HandleProduct` allows one handler per product id (it asserts on a second). `HandleDefaultProduct(handler)` catches products with no handler of their own, which suits a game that routes every product through one function keyed by a config table.

## Granting developer products

razormarket runs a product handler only for a player in this server, after `IsAlreadyGranted` said no and after it claimed the receipt. The handler's contract:

1. **Grant and record `receipt.PurchaseId` in the same save, and yield until it is written.** Return `true` only then. The ledger alone can't promise exactly once: if a grant is saved and the server dies before the ledger write, the profile is the only record.
2. **Return `false` (or error) to have the purchase retried.** Never return `true` for a grant that didn't happen.
3. **Keep it fast.** After `ClaimTimeout` (60 s) another server may take the claim over.
4. **Never grant into data that won't be saved**, such as a stand-in profile used because the real one failed to load.

The purchase side of the razordata `DataService` from `chnlk-data`, which loads `profiles` and handles session locking and migrations:

```lua
-- server/DataService.luau (purchase part; Save has purchases: { [string]: number })

-- The player's loaded profile, or an error. An error is "unknown", not "no":
-- razormarket then leaves the receipt for Roblox to deliver again, before claiming it.
local function saveableProfile(player: Player): any
	local deadline = os.clock() + 10
	while not profiles[player] and player.Parent and os.clock() < deadline do
		task.wait(0.5)
	end
	local profile = profiles[player]
	if not profile or not profile:IsActive() then
		error(`no saveable profile for {player.UserId}`)
	end
	return profile
end

-- razormarket's IsAlreadyGranted: does the saved profile record this purchase?
function mod.hasPurchase(player: Player, purchaseId: string): boolean
	local profile = saveableProfile(player)
	if not profile.Data.purchases[purchaseId] then
		return false
	end
	-- Recorded by an earlier try whose save failed: it counts only once written.
	return profile:Save()
end

-- Runs grant on the profile, records purchaseId with it, and yields until saved.
function mod.grantPurchase(player: Player, purchaseId: string, grant: (Save) -> ()): boolean
	local profile = saveableProfile(player)
	if not profile.Data.purchases[purchaseId] then
		grant(profile.Data)
		profile.Data.purchases[purchaseId] = os.time()
	end
	return profile:Save()
end
```

- Wait for the profile in `IsAlreadyGranted`, as above: it runs before the claim, so the wait doesn't eat into `ClaimTimeout`.
- Update live state and UI (a Blink event to the buyer) after `Save()` returns `true`, never before. A failed save leaves the item in memory and the receipt open, and the retry finds it recorded and only saves again, so nothing is granted twice.
- **Shutdown.** razormarket's `BindToClose` waits up to `ShutdownWait` (20 s) for in-flight receipts; razordata releases every profile in its own (25 s); ChainLink's `close` hooks get 25 s; Roblox runs them all at once within 30 s. A grant whose `Save()` loses the race to the release returns `false`, which is safe: the release wrote whatever the grant had already put in the profile, and the retried receipt finds it through `IsAlreadyGranted` on the next server. Don't raise `ShutdownWait` above about 25.
- The `purchases` map grows by one entry per purchase. A game that sells many consumables can drop entries older than a few months on load; never trim by count, since a burst of purchases could push out one that is still being retried.
- Log each grant (PurchaseId, UserId, ProductId, `receipt.CurrencySpent`) for support and refund questions. Pass `Logger` to `Configure` to route razormarket's own warnings and errors.

## Game passes

```lua
RazorMarket.HandleGamePass(Products.vip, function(player, passId)
	vip[player] = true -- in memory; cleared in playerRemoving
end)
```

- A pass handler runs on **every join** for an owner and when the pass is bought in-game, so it must be safe to run again. A pass may have several handlers.
- Keep pass perks in memory, derived from ownership, and don't save "owns the pass" to the profile: Roblox is the source of truth, and refunds and gifts change it.
- `RazorMarket.OwnsGamePass(player, passId)` checks ownership at the moment of use, with retries and a per-player cache. A failed check returns `false` and isn't cached, so read `false` as "not now", never as a fact to store.
- A pass bought on the website mid-session stays unseen until the player rejoins or you call `RazorMarket.InvalidatePass(player, passId)`.

## Subscriptions

Experience subscriptions don't go through `ProcessReceipt`. `RazorMarket.HandleSubscription("EXP-...", handler)` calls `handler(player, subscriptionId, status)` on every join and whenever the status changes (purchase, cancellation, expiry). Grant perks when `status.IsSubscribed` is `true` and **take them away** when it is `false`. Never save subscription perks; derive them from the current status. `RazorMarket.IsSubscribed(player, id)` and `GetSubscriptionStatus` read the cached status.

## Prompting and showing prices

- **Prompting.** A client can prompt directly (`MarketplaceService:PromptProductPurchase(Players.LocalPlayer, id)`), which needs no round trip. Prompt from the server instead (`RazorMarket.PromptProduct`, `PromptGamePass`, `PromptSubscription`, after a Blink request validated as in `chnlk-security`) when the server must first decide the offer is valid: limited stock, a hold on a shared event, a policy restriction. `PromptGamePass` skips owners; `PromptSubscription` skips known subscribers.
- **Prices.** Read them on the client with `MarketplaceService:GetProductInfoAsync(id, Enum.InfoType.Product)` (or `Enum.InfoType.GamePass`). `PriceInRobux` is what this player pays after regional pricing and the Plus discount, and `UserBasePriceInRobux` is the price before discounts, for a strikethrough. Wrap the call in `pcall`, cache it for the session, and hide the price if it fails. Don't show prices from `RazorMarket.GetProductInfo`: it runs on the server, caches one answer for every player and uses the deprecated `GetProductInfo`. The Creator Dashboard's Dynamic Price Check finds prices still hardcoded in UI.
- **UX.** Show what is being bought and its price before prompting, disable the buy button while a prompt is open, and play the success feedback when the server's Blink event says the grant is saved.

## Roblox Plus (formerly Premium)

- Check `player.HasRobloxSubscription` (the docs prefer it to `MembershipType == Enum.MembershipType.Premium`) and react to `player:GetPropertyChangedSignal("HasRobloxSubscription")` on the server.
- Prompt with `MarketplaceService:PromptRobloxSubscriptionPurchase(player)`; `PromptPremiumPurchase` is deprecated. Prompt only from a clear, player-initiated action. `PromptRobloxSubscriptionPurchaseFinished` only says the prompt closed: grant a sign-up reward once `HasRobloxSubscription` turns `true`. Roblox pays the creator for each new subscriber who signs up through this prompt.
- Plus perks are cosmetic or convenience, never pay-to-win or required to progress.
- Engagement-based Premium Payouts were replaced by Creator Rewards in July 2025. They need no code; never inflate playtime with AFK farms or anti-idle tricks.

## Robux transfers

razormarket doesn't handle them. `MarketplaceService:PromptRobuxTransferAsync(sender, receiverUserId, amount)` (server only) delivers receipts to `MarketplaceService:BindReceiptHandler(Enum.ReceiptType.RobuxTransferSender, ...)` and `RobuxTransferReceiver`, which return `Enum.ReceiptDecision.Processed` or `NotProcessedYet`. Binding these two types doesn't affect razormarket. Apply the same rules: key any grant on `TransferRequestId`, save it with the grant, and return `Processed` only after the save.

## Policy

- Hide paid random items (loot boxes, gacha) from players whose `PolicyService:GetPolicyInfoForPlayerAsync(player).ArePaidRandomItemsRestricted` is `true`, or sell those items directly instead. Until the policy answers, or if it fails, treat the player as restricted. Show odds wherever paid random items are sold. The rest of PolicyService is in `chnlk-moderation`.
- If purchased items can be traded or gifted, regional prices invite arbitrage: read `MarketplaceService:GetUsersPriceLevelsAsync` on join and limit transfers between players with different price levels.
- No dark patterns: no fake timers, no misleading "free" buttons, no prompt on join.

## Testing

- Studio test purchases are free and go through razormarket like real ones. With *Enable Studio Access to API Services* off, the ledger fails and receipts stay unprocessed; razormarket logs one error explaining this. Turn the setting on against a test universe, or use `UseLedger = not RunService:IsStudio()` as above. Keep razordata on a Studio-only store name too (see `chnlk-data`).
- `RazorMarket._processReceipt(receipt)` runs the real pipeline on a fake receipt. Call it from a Studio-only debug path or spec to check that the first delivery grants, a duplicate returns `PurchaseGranted` without granting again, two deliveries at once grant once, and an unknown product stays unprocessed. Never call it in production code. `_useServices` swaps in fake services on a cloned copy of the module.
- Also test: the player leaves mid-purchase, `Save()` fails (the receipt is retried and granted once), and the server shuts down with a receipt in flight. Running these is in `chnlk-testing`.

## Review checklist

1. No `MarketplaceService.ProcessReceipt =` and no `BindReceiptHandler(Enum.ReceiptType.DeveloperProduct, ...)` anywhere outside razormarket?
2. `Configure` and handlers in `init`, `RazorMarket.Start()` once, in one Service's `start`?
3. `IsAlreadyGranted` set; it errors (not `false`) when the profile isn't loaded, and returns `true` only for a saved record?
4. Each product handler grants and records `PurchaseId` in the same profile and returns `Save()`'s result, never `true` without a save, never into a stand-in profile?
5. Nothing granted from `Prompt*PurchaseFinished` or a client remote?
6. Pass and subscription handlers safe to repeat, perks kept in memory and never saved; subscription handlers take perks away too?
7. Prices read on the client with `GetProductInfoAsync`, not hardcoded or taken from the server?
8. Plus checked with `HasRobloxSubscription`, prompted with `PromptRobloxSubscriptionPurchase`, perks not pay-to-win?
9. `UseLedger` off only in Studio?
10. Paid random items hidden or sold directly when policy restricts them, with odds shown?
