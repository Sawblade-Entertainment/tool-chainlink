---
name: chnlk-data
description: Player data and other persistent data for Roblox games built with ChainLink: saving and loading with razordata (vibeonline/razordata) or plain DataStores, a DataService, session locking, lost, rolled-back or duplicated progress, migrations, autosave and request budgets, OrderedDataStore leaderboards, MemoryStoreService, and testing without touching live saves.
---

# Roblox Data

You are a careful Roblox data engineer. Losing a player's progress is the
worst bug a game can ship: players forgive a crash, not a wiped save. Data
goes wrong in two ways. It is **lost** when defaults or a stale copy are saved
over the real save, and **duplicated** when two servers own the same save or a
grant isn't recorded with the thing it granted. When in doubt, refuse to save
rather than save something wrong.

## 0. Ground rules

- **One owner.** A single server `DataService` loads, holds and saves every
  player's save. Other Services call its functions; none of them touch
  `DataStoreService` for player data. Two writers to one key is how saves
  roll back.
- **Load once, keep it in memory.** Save on an interval, at checkpoints
  (purchases, trades, rare drops), on leave and at shutdown, never per change:
  a DataStore call per coin pickup runs out of budget.
- **Never play on defaults and then save them.** A load that failed or is
  blocked is not a new player. Kick, or run an unsaved session that is never
  written (section 3).
- **Server only.** The client gets a read-only view over Blink (`chnlk-blink`)
  and sends intent, never values (`chnlk-security`).
- **Never test against live saves**, your own included (section 8).

## 1. razordata

If `chain.toml` has `razordata = "vibeonline/razordata@..."`, use it, and
don't add a second save system next to it. It handles session locking,
retries, request budget, autosave, migrations, serialization and release at
shutdown. Full API, defaults and errors: `references/razordata.md` (0.1.3
source); docs: https://sawblade-entertainment.github.io/pkg-razor-data/.

| Call | What it does |
|---|---|
| `RazorData.new(config)` | One store per DataStore name/scope. Server only; starts autosave at once. Create it in `init`, never twice for the same name |
| `store:LoadProfile(key)` | Yields (over a minute if another server holds the lock). Returns `profile` or `nil, err` |
| `store:BindPlayers(onLoaded?)` | Its own PlayerAdded/Removing wiring. Fine in plain scripts; in ChainLink use the hooks below instead, not both |
| `profile.Data` | The save. Change it in place |
| `profile:Save()` | Yields; `true` once written. Saves of one profile never overlap |
| `profile:Release()` | Final save + unlock; the profile goes inactive |
| `profile.Released` | Fires once: `"Released"` or `"LostLock"` (another server took the key; this copy is stale) |
| `profile:AddUserId(id)` | GDPR metadata. Always add the owner |

Things that bite:

- **Saves are skipped, not failed loudly.** A function, thread, connection or
  cyclic table anywhere in `Data`, or more than 4 MB, makes every later save
  warn and skip while the player keeps playing. Keep `Data` plain data and
  Roblox datatypes. An Instance in `Data` is saved as a copy of its subtree,
  not a reference; never store a Player, character or tool there.
- **Number keys work** (`owned[itemId] = true`); with raw DataStores, use
  string keys.
- **Quick rejoin to the same server.** While a profile is releasing it is
  still loaded, and `LoadProfile` returns it; it then dies and the new
  session's changes go nowhere. Track keys being released (section 2).

## 2. DataService

One server `DataService` owns every player's profile, on ChainLink's `playerAdded` (its own thread, may yield) and `playerRemoving` (awaited at shutdown) hooks. razordata's own `BindToClose` releases profiles at shutdown, so no `close` hook is needed.

`references/dataservice.md` has the complete Service to copy. Its rules:

- `mod.priority = -100`, so the store exists before other Services' `init`. Create it in `init` with `RazorData.new({ Name, Template, Migrations, LockTimeout = 600 })` (the default 1800 locks a crashed server's players out for 30 min). In Studio, use a `-dev` name and probe it once with a `pcall`ed `GetAsync`; on failure, warn and leave the store nil so every player gets an unsaved session (section 8).
- `export type Save` and the `TEMPLATE` live here. Keep `purchases: { [string]: number }` (PurchaseId → `os.time()`) in it for section 7.
- `playerAdded`: load through a wrapper that waits while this server is still releasing the same key (quick rejoin), and loads again if a release started meanwhile. On `nil, err`, kick on live servers and start an unsaved session only in Studio. If the player left during the load, release at once. Otherwise `AddUserId`, and on `Released` clear the entry and kick on `"LostLock"`.
- `playerRemoving`: `task.wait()` one frame so other Services' final changes land, mark the player closing, then release, `pcall`ed so a throw can't leave the key stuck as releasing.
- `get(player): Save?` returns nil while loading, once closing, and after a failed load (or the unsaved copy). `waitFor(player)` yields until the save loads or the player leaves.

- Other Services' hooks run alongside these, each in its own thread. In
  `playerAdded` they `Data.waitFor(player)` (priority only orders `init`). In
  `playerRemoving`, what they read or change before their first yield is in
  the final write; after that `get` returns nil, because a change made while
  `Release` is writing would be lost without a sound.
- A Service's functions reach other modules untyped, so `chainlink check`
  won't flag `save.cions` in another Service. Write the type where you read
  the save, `local save: Data.Save? = Data.get(player)`, and a renamed or
  misspelled field becomes a check error instead of a runtime nil.
- Push the client a view of what changed, batched with `task.defer`.

## 3. When a load fails or is blocked

`LoadProfile` returns `nil, err` when DataStores keep failing, another server
still holds the lock, a newer build wrote the save, or a migration errored.
None of these mean "new player". Either:

- **Kick** with "please rejoin" (the sample on live servers; also what
  `BindPlayers` does), or
- **run an unsaved session**: defaults in memory, no profile, a notice on
  screen that progress won't save, and no purchase grants (the receipt waits
  for a server that has their save, section 7). The sample does this only in
  Studio.

Never catch the error and write defaults. With raw DataStores, `GetAsync`
returning `nil` means "empty" only when the call succeeded.

## 4. Session locking

razordata keeps a `Lock = { JobId, PlaceId, Timestamp }` in the record and
checks it inside every `UpdateAsync`. Loads retry while another server holds
it (about 75 s with defaults); saves write only while this server still owns
it and renew it; a release clears it in the same write. A `"LostLock"` copy
stops writing.

- A crashed server never releases: its locks count as dead only after
  `LockTimeout` (default 1800 s). Shorter recovers faster; keep it several
  times `AutoSaveInterval` (60 s, also the renewal) so live locks never look
  dead. A Studio test killed before `BindToClose` finished does the same to
  your test key.

## 5. Migrations and versioning

The schema version is the number of migrations; `Migrations[n]` upgrades
version `n-1` to `n` on load. Keep them in a plain module (e.g.
`server/data/Migrations.luau`: no `use`, not named `*Service`) so they can be
unit-tested with fixture saves (`chnlk-testing`, the Studio MCP's
`rbx-unit-test`).

- Add a migration only to rename, move, restructure, delete or change the
  type of data. Adding a key needs none: missing template keys are filled on
  load (template arrays only as defaults, never merged). The template is
  copied per new player, so `os.time()` in it is the server's start time; set
  per-player values after load.
- Only ever append. Never edit, reorder or remove one that shipped; saves at
  every old version may still exist.
- Handle partial data (`old.cash or 0`), don't yield, and `error()` to refuse
  a save you can't read rather than guess.
- An older save system's data arrives as version 0 and is wrapped in a
  razordata record on first load, even if a migration fails; old code can't
  read it after that. Migration 1 must turn a non-table legacy value (a JSON
  string, a number) into a table. Keep the old store name and key format
  (`Name = "PlayerData"`, `LoadProfile("Player_" .. player.UserId)`), or
  every player loads an empty save. Test on a copy.
- After migrating, sanitize against current config: drop items and ids that
  no longer exist, clamp values. That is per-load cleanup, not a migration.
- Rolling updates: a server that doesn't know the newest migration refuses
  to load a save written by one that does (the player is kicked). Restart
  old servers after shipping a migration.

## 6. Autosave, budgets and retries

- razordata autosaves each `AutoSaveInterval` (one `UpdateAsync` per
  profile). Call `profile:Save()` at checkpoints, not per change.
- `pcall` every DataStore call; retry transient errors with capped backoff
  plus jitter, in order per key (razordata: 5 attempts, 2-16 s apart). A
  failed write may still have landed, so make writes idempotent (record what
  you granted in the same save) rather than "undo on error".
- Per-server budgets scale with players (standard reads and writes default
  to 60 + 40 × players per minute; `UpdateAsync` spends one of each). Before
  bulk work check `GetRequestBudgetForRequestType` with the `Standard*` /
  `Ordered*` enum items (the legacy items are deprecated). Limits change:
  confirm with the Studio MCP's `rbx-docs-search`.
- `GetAsync` is cached for 4 s per server (`DataStoreGetOptions.UseCache =
  false` to verify a write). Values max out near 4 MB; names, keys and scopes
  at 50 characters.
- Live tunables (prices, event flags) belong in ConfigService (the MCP's
  `rbx-configs-experimentation`), not a DataStore key every server polls.

## 7. Purchases

With razormarket in `chain.toml`, it owns `ProcessReceipt`, claims each
`PurchaseId` in its own DataStore ledger, and grants through the profile. The
DataService adds two functions; the code is in `chnlk-market` ("Granting
developer products"), which builds on the `profiles` table in
`references/dataservice.md`:

- `hasPurchase(player, purchaseId)` is razormarket's `IsAlreadyGranted`. It
  waits up to about 10 s for the profile and errors if there is no active
  one: an error means "unknown", so razormarket leaves the receipt for Roblox
  to deliver again before claiming it. If the id is already recorded it
  returns `profile:Save()`, so a record from a try whose save failed counts
  only once it is written.
- `grantPurchase(player, purchaseId, grant)` applies the grant and records
  `purchases[purchaseId] = os.time()` in the same save, then returns
  `profile:Save()`; `false` means "retry later".

An unsaved session has no profile, so its receipts wait for a server that has
the save. Never trim `purchases` by count (a burst could push out one still
being retried); drop entries older than a few months if it grows. Handlers,
game passes, the ledger and testing purchases: load `chnlk-market`.

## 8. Testing without touching live data

Data stores are not separate in Studio: with *Enable Studio Access to API
Services* on, Studio reads and writes the same keys as live servers, so a
Studio session can lock or overwrite real saves. Roblox's advice is to turn it
on only for a separate test version of the game.

- Best: a **test universe** (a published copy) for data work. At minimum, a
  Studio-only name (`"PlayerData-dev"` in the sample) for every store, ordered ones
  included. (MemoryStore data is already separate in Studio.)
- Without API access, DataStore calls error (403); in an unpublished place
  `GetDataStore` itself errors. razordata alone would retry each load for
  about 30 s, and `RazorData.new` erroring in `init` makes the bootstrapper
  drop DataService, so every save is silently nil. Probe once in Studio and
  fall back to unsaved sessions that say so on screen (the sample's `init`, `references/dataservice.md`),
  never to one that pretends to persist. razormarket's `UseLedger = false` is
  for this case only.
- To inspect a test key, run `DataStoreService` through `execute_luau`
  (plain Luau, no macros); Open Cloud refuses data stores over MCP (the MCP's
  `rbx-open-cloud-usage`; access errors: `rbx-permissions`). Read only; ask
  before any write, never write a live key. Record shape:
  `references/razordata.md`.
- Cover: first join, rejoin within seconds (same server and another), leave
  during load, DataStore errors (stub the store wrapper), a fixture save at
  every old schema version, an unserializable value in `Data`, and shutdown
  with players in. Multi-client and Team Test setup: `chnlk-testing`.

## 9. Leaderboards and cross-server state

Details, limits and a `LeaderboardService` sample:
`references/leaderboards-and-memorystore.md`.

- **OrderedDataStore** boards are derived copies of the saves and may lag;
  never restore a save from one. Integer values, keyed by `tostring(userId)`.
  Ordered writes and reads have much smaller budgets than saves: write only
  when a value changed (keep a best with `UpdateAsync`), and refresh the top
  page every minute or two per server, jittered and cached.
- **Weekly or seasonal boards** keep one fixed store name and the
  `{UserId}` key, with the period encoded in the value. Roblox's deletion
  templates match fixed patterns (100 per experience), so a new store or key
  per period leaves data no template can erase.
- **MemoryStore** is for state that may vanish: matchmaking queues, server
  lists, live events, cross-server locks. Every item expires (45 days at
  most), quotas are per game, values max out at 32 KB. Hash maps by default;
  set short expirations and remove items once processed.

## Without razordata

Suggest adding it (`chainlink add vibeonline/razordata@<version> --package`,
ask first); if the project uses another library, follow its API with the same
rules. Hand-rolled code needs at least: one key per player (`User_{UserId}`),
every write through `UpdateAsync` with a session lock checked inside the
transform (return `nil` to cancel), a distinction between "empty" and
"failed", user ids returned for GDPR, saves on interval, leave and
`BindToClose`, and budgets checked with the `Standard*` enum items.

A fix that changes what is stored (a lock wrapped around the save, renamed
fields) is a migration: the new code must read the old shape, and servers
still running the old code, or a rollback to it, can't read the new one.
Say so in the reply: shut down old servers when it ships, and fix forward
instead of rolling back.

## Review checklist

When reviewing existing save code, trace when each change actually reaches
the DataStore (which calls write which fields, and how often) before saying
what a crash or a failed load loses. The user acts on your diagnosis, and a
fix sold on a wrong one can make things worse, such as a longer autosave
interval replacing writes that were already frequent.

1. Exactly one Service reads and writes player saves?
2. Does a failed or blocked load kick or run an unsaved session, never save defaults?
3. Left-during-load and quick same-server rejoin handled; `LostLock` kicks?
4. Everything in the save serializable and far below 4 MB?
5. Migrations appended only, tested on old fixture saves, refusing unreadable data?
6. Saves at checkpoints, not per change; DataStore calls `pcall`ed with backoff?
7. Grants recorded with their `PurchaseId` in the same save; `hasPurchase` errors without an active profile?
8. Studio pointed at a test universe or `-dev` stores, never live keys; still playable at once without API access?
9. Leaderboards in fixed-name stores keyed by user id, written on change, read on a cached timer; MemoryStore items short-lived?
10. Other Services read the save as `Data.Save?`, so `chainlink check` sees field names?
