# razordata reference

Checked against `vibeonline/razordata@0.1.3` (`Sawblade-Entertainment/pkg-razor-data`,
`src/init.luau`, `src/Migrations.luau`, `src/Serializer.luau`). If the project pins a
different version, read that version's source before relying on a detail here:

```bash
gh api "repos/Sawblade-Entertainment/pkg-razor-data/contents/src/init.luau?ref=v<version>" -H "Accept: application/vnd.github.raw"
```

In ChainLink: `local RazorData = use "razordata"` (it syncs to `ReplicatedStorage.packages.razordata`).
Requiring it anywhere is fine; `RazorData.new` asserts `RunService:IsServer()`.

## Module

| Member | Notes |
|---|---|
| `RazorData.new(config): Store` | Creates the DataStore handle (`GetDataStore(Name, Scope)`) and starts the autosave loop immediately. Create each store once; never two stores for the same name and scope |
| `RazorData.Serializer` | `Encode`, `Decode`, `RegisterType`, `RegisterInstanceProperties` |
| `RazorData.Migrations` | `new(steps)`, `migrator:Run(data, fromVersion)`, `Reconcile(data, template)` |
| (on require) | Binds `game:BindToClose` and releases every loaded profile of every store in parallel, waiting at most 25 s |

## Config

| Field | Default | Notes |
|---|---|---|
| `Name` | required | DataStore name (≤ 50 characters) |
| `Template` | required | Deep-copied for new profiles; missing keys in old saves are filled from it |
| `Migrations` | `{}` | Array of `(data) -> data?`; schema version = `#Migrations` |
| `Scope` | `nil` | DataStore scope |
| `AutoSaveInterval` | `60` | Seconds; each autosave also renews the lock |
| `LockTimeout` | `1800` | Seconds before an unrenewed lock counts as dead |
| `LoadRetries` | `6` | Load attempts while another server holds the lock |
| `RetryDelay` | `5` | Wait after attempt `n` is `RetryDelay * n` (5, 10, 15, 20, 25 s with defaults) |

## Store

| Member | Notes |
|---|---|
| `store:LoadProfile(key: string \| number): (Profile?, string?)` | Yields. `key` is `tostring`ed. Returns the existing profile if the key is already loaded here (including one that is mid-release). Concurrent loads of one key wait for the first and get the same profile |
| `store:GetProfile(key)` | No yield; `nil` if not loaded |
| `store:BindPlayers(onLoaded?)` | Loads every current and future player keyed by `UserId`, kicks on load failure ("Your data failed to load, please rejoin. (err)"), releases on leave, releases if they left during the load, kicks on `LostLock`. Call once per store. Does not guard a quick rejoin to the same server |
| `store.Profiles` | `{ [string]: Profile }`, read only |

## Profile

| Member | Notes |
|---|---|
| `profile.Key` | The DataStore key (string) |
| `profile.Data` | The save. Already migrated and reconciled |
| `profile.Meta` | `LoadCount`, `LastLoaded`, `LastSaved` (only set after a confirmed write); saved with the record; you may add fields |
| `profile.UserIds` | Written as key metadata on every write |
| `profile.Released` | `RBXScriptSignal` with `"Released"` or `"LostLock"`; fires once |
| `profile:IsActive()` | `true` until released or the lock is lost |
| `profile:Save(): boolean` | Yields; waits for an in-flight save of the same profile first. `false` if inactive, skipped or failed |
| `profile:Release(): boolean` | Final save that also clears the lock. On failure it tries a lock-only write; if that fails too the lock expires after `LockTimeout`. The profile shuts down (`Released` fires) either way |
| `profile:AddUserId(id)` | Duplicates ignored |

## Load errors

| Message | Cause |
|---|---|
| `DataStore error: ...` | `UpdateAsync` failed 5 times |
| `Profile is session-locked by another server` | Still locked after `LoadRetries` attempts |
| `Record schema is newer than this server; refusing to load` | Saved by a build with more migrations; nothing written |
| `Decode failed: ...` | Stored data couldn't be deserialized |
| `Migration failed: ...` | A migration errored; stored `Data`/`SchemaVersion` unchanged |
| `Profile build failed: ...` | Other error while building (e.g. reconcile) |
| anything else | `LoadProfile` itself errored |

After the lock was taken, a failed build clears the lock again. The record has still been written
by then (`Meta.LoadCount`/`LastLoaded` updated, a legacy value wrapped in a record).

## Timing

- Every `UpdateAsync` (load, save, release, unlock) first waits while
  `GetRequestBudgetForRequestType(Enum.DataStoreRequestType.UpdateAsync) < 1`
  (checking once a second), then tries up to 5 times with waits of 2, 4, 8, 16 s.
- Worst-case load while locked: about 75 s of lock retries plus DataStore retries.
- A normal server hop: the old server releases within a second or two, so the
  second attempt (after 5 s) usually succeeds.
- Autosave spawns a save for every loaded profile every `AutoSaveInterval` seconds.

## Record shape

```lua
{
    __rzRecord = true,
    Data = <Serializer-encoded data>,
    SchemaVersion = <number>,
    Lock = { JobId = "...", PlaceId = 123, Timestamp = <os.time()> } | nil,
    Meta = { LoadCount = 12, LastLoaded = ..., LastSaved = ... },
}
```

A key whose value isn't a record (written by another system) is wrapped as schema version 0
and runs through every migration. Studio sessions use `JobId = "studio-<guid>"`.

## Saves that are skipped

`Save`/`Release` skip the write (warning in Output, return `false`, last good save kept) when:

- encoding fails: a function, thread, `RBXScriptConnection` or other unsupported type, or a
  cyclic table, anywhere in `Data`;
- the encoded JSON is over 4,000,000 bytes (measured on the first save, after a failure, on
  release and while the last measurement was over 2 MB).

A skipped `Release` still unlocks and shuts the profile down.

## Reconcile rules

`Migrations.Reconcile(data, template)` after migrations on every load:

- Adds template keys missing from `data` (tables are copied).
- Recurses into nested dictionary tables.
- Never overwrites or deletes existing values.
- Array-shaped template tables are only a default for a missing key; their items are never
  merged into a saved array.
- If the migrated data isn't a table, it is replaced by `{}` and filled from the template, so a
  legacy non-table save must be converted by migration 1 (or rejected with `error`).

## Serializer

- Primitives: `nil`, `boolean`, `string`, `number` (NaN and ±inf preserved), `buffer` (base64).
- Tables: arrays, string-keyed dictionaries, and tables with mixed or non-string keys (stored as
  key/value pairs; keys can be any supported type).
- Datatypes: `Vector2`, `Vector3`, `Vector2int16`, `Vector3int16`, `CFrame`, `Color3`,
  `BrickColor`, `UDim`, `UDim2`, `Rect`, `NumberRange`, `NumberSequence`, `ColorSequence`,
  `EnumItem`, `Enum`, `DateTime`, `Font`, `PhysicalProperties`, `Ray`, `Region3`,
  `Region3int16`, `Faces`, `Axes`, `TweenInfo`.
- Instances: saved as a copy (class, name, whitelisted properties, attributes, tags, archivable
  children). Properties that hold Instances are skipped. Classes that can't be created on load
  are skipped with a warning. Add properties with
  `Serializer.RegisterInstanceProperties(className, { "Prop" })`.
- Custom table types: `Serializer.RegisterType(name, isFn, encodeFn, decodeFn)`. Register before
  any profile loads, never rename a registered type that is in saved data (unknown tags decode to
  the raw table with a warning), and return JSON-safe values from `encodeFn`.
- `Serializer.Encode`/`Decode` also work for MemoryStore and MessagingService payloads.

## Shutdown budget

Roblox gives all `BindToClose` callbacks about 30 s together. razordata waits up to 25 s for
releases; ChainLink's bootstrapper waits up to 25 s for `close` hooks and running
`playerRemoving` hooks; razormarket waits `ShutdownWait` (default 20 s) for in-flight receipts.
They run in parallel, so keep your own `close` work short.
