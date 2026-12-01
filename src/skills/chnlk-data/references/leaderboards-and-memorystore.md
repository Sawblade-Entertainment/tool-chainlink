# Leaderboards and MemoryStore

Limits below are from the Roblox docs as of November 2026. They change; confirm with the
Studio MCP's `rbx-docs-search` skill (`cloud-services/data-stores/error-codes-and-limits.md`,
`cloud-services/memory-stores.md`) before designing around a number.

## Leaderboards with OrderedDataStore

The player's save is the source of truth. A leaderboard is a derived copy that may lag behind;
never restore a save from it.

- Values must be integers. Store fractional scores scaled (`math.floor(seconds * 1000)`).
- One ordered store per board, with a fixed name (`Wins`), keyed by `tostring(userId)`.
  Register an "Ordered Key" right-to-be-forgotten template for it (store `Wins`, key
  `{UserId}`). Templates match fixed patterns and an experience gets 100, so never put a
  date or period in the store name, scope or key; for weekly or seasonal boards see below.
- Use the same Studio-only naming as the player store (`Wins-dev`) so tests don't post to the
  live board.
- **Writes**: per-server ordered write budget defaults to 30 + 5 × players per minute, far less
  than standard writes. Write only when the value changed, on leave, at round end or on a slow
  timer. Keep a best with `UpdateAsync` (return `nil` to leave a better stored value alone);
  `IncrementAsync` for counters.
- **Reads**: `GetSortedAsync(ascending, pageSize, minValue?, maxValue?)`, `pageSize` 1-100.
  The ordered list budget defaults to 5 + 2 × players per minute per server, so refresh every
  minute or two, start each server's loop at a random offset, and cache the result for every
  player in the server.
- **Names**: resolve the page's user ids in one `UserService:GetUserInfosByUserIdsAsync` call,
  `pcall`ed, cached per user id. Names change, so don't store them in the board.
- **In-server scores** (`leaderstats`) come from the live save, not the ordered store.
- **Showing it**: a SurfaceGui parented under Workspace gets no clicks or scrolling. For a
  board in the world that players scroll, put the SurfaceGui in `PlayerGui` with `Adornee`
  set to the board part, or show it in a ScreenGui.

```lua
-- server/LeaderboardService.luau (assumes the Save type has `wins: number`)
local DataStoreService = use "DataStoreService"
local RunService = use "RunService"
local UserService = use "UserService"
local Data = use "./DataService"

export type Row = { userId: number, name: string, wins: number }

local wins = DataStoreService:GetOrderedDataStore(if RunService:IsStudio() then "Wins-dev" else "Wins")
local names: { [number]: string } = {}
mod.top = {} :: { Row }

local function submit(player: Player)
    local save: Data.Save? = Data.get(player) -- typed, so check catches a renamed field
    if not save then
        return
    end
    local value = save.wins
    local ok, err = pcall(wins.UpdateAsync, wins, tostring(player.UserId), function(old: number?)
        return if old == nil or value > old then value else nil
    end)
    if not ok then
        warn(`[LeaderboardService] submit failed: {err}`)
    end
end

local function refresh()
    local ok, pages = pcall(wins.GetSortedAsync, wins, false, 50)
    if not ok then
        return -- keep showing the last good page
    end
    local entries = (pages :: DataStorePages):GetCurrentPage()
    local missing = {}
    for _, entry in entries do
        local userId = tonumber(entry.key)
        if userId and not names[userId] then
            table.insert(missing, userId)
        end
    end
    if #missing > 0 then
        local okInfo, infos = pcall(UserService.GetUserInfosByUserIdsAsync, UserService, missing)
        if okInfo then
            for _, info in infos do
                names[info.Id] = info.DisplayName
            end
        end
    end
    local rows: { Row } = {}
    for _, entry in entries do
        local userId = tonumber(entry.key)
        if userId then
            table.insert(rows, { userId = userId, name = names[userId] or "?", wins = entry.value })
        end
    end
    mod.top = rows
end

function mod:start()
    task.wait(math.random() * 30) -- servers started together don't refresh together
    while true do
        refresh()
        task.wait(120)
    end
end

function mod:playerRemoving(player: Player)
    submit(player) -- reads the save first thing, before DataService's final write hides it
end
```

Also call `submit` at round end or when a record is beaten, not on every point.

Write from inside `playerRemoving`, not from a thread it spawns: at shutdown the bootstrapper
waits (up to 25 s) for `playerRemoving` hooks that are still running, but not for threads they
started. Writes you hold for a batch timer need a `close` hook that flushes them, or the last
wins before a shutdown miss the board until that player's next win.

### Weekly and seasonal boards

Keep the fixed store and `{UserId}` key and put the period in the value:
`period * SCALE + score`. Every value from this period sorts above every value from earlier
ones, so the "keep the larger" transform above works across the reset, and a
`minValue`/`maxValue` range returns only this period. Each player has one entry that the new
period overwrites, so nothing piles up.

```lua
-- In LeaderboardService, beside `wins` (assumes the Save has `week: number, weekWins: number`;
-- the game resets weekWins when save.week ~= currentWeek()).
local weekly = DataStoreService:GetOrderedDataStore(if RunService:IsStudio() then "WeeklyWins-dev" else "WeeklyWins")
local SCALE = 1_000_000_000 -- scores stay below this
local WEEK = 7 * 24 * 60 * 60

-- Whole weeks since Monday 1970-01-05 00:00 UTC, so the board turns over on Monday.
local function currentWeek(): number
    return (os.time() - 4 * 24 * 60 * 60) // WEEK
end

local function submitWeekly(player: Player)
    local save: Data.Save? = Data.get(player)
    if not save or save.week ~= currentWeek() or save.weekWins == 0 then
        return
    end
    local value = save.week * SCALE + save.weekWins
    local ok, err = pcall(weekly.UpdateAsync, weekly, tostring(player.UserId), function(old: number?)
        return if old == nil or value > old then value else nil
    end)
    if not ok then
        warn(`[LeaderboardService] weekly submit failed: {err}`)
    end
end

-- In refresh: only this week's entries; earlier weeks sort below the range.
local week = currentWeek()
local ok, pages = pcall(weekly.GetSortedAsync, weekly, false, 50, week * SCALE, week * SCALE + SCALE - 1)
-- each row's score is entry.value - week * SCALE
```

- Keep encoded values below 2^53 so Luau numbers stay exact (`week * SCALE` is about
  3 × 10^12 today).
- Last week's board disappears entry by entry as players post this week. To show last
  week's winners, copy the top page into a standard data store key when the week turns.
## MemoryStore: short-lived cross-server state

Use it for matchmaking queues, server browsers, live event state, cross-server locks, trades in
progress and global rate limits. Never for anything that must persist: every item expires (the
maximum expiration is 3,888,000 s, 45 days), and the game has a memory quota
(64 KB + 1.2 KB × users) and a request quota (1000 + 120 × concurrent users request units per
minute), both per game rather than per server.

| Structure | Use for |
|---|---|
| `MemoryStoreService:GetHashMap(name)` | Key/value state. Spreads load across partitions; the default choice |
| `MemoryStoreService:GetSortedMap(name)` | State you need in order (top bids, a ranked lobby list). One partition per map |
| `MemoryStoreService:GetQueue(name, invisibilityTimeout?)` | FIFO work: matchmaking, jobs. Read, process, then `RemoveAsync` the read items |

- Set the shortest expiration that works on every write, and delete items once processed;
  expiration is the safety net, deletion is how memory is freed.
- One item's value is at most 32 KB. Shard big structures and hot hash-map keys.
- `pcall` every call and back off on throttling (`RequestThrottled`, `...OverLimit`) and
  `DataUpdateConflict`; use `UpdateAsync` for read-modify-write.
- Values must be JSON-safe. `RazorData.Serializer.Encode`/`Decode` handles Roblox types.
- Studio and live MemoryStore data are separate, so Studio tests are safe, but quotas scale with
  users and are tiny with one tester.
- Broadcasting an event to other servers is MessagingService, not storage. It only runs on game
  servers; from Studio or the agent, publish with Open Cloud (`rbx-open-cloud-usage`).
- Over MCP, memory stores work through either `execute_luau` or Open Cloud, gated by the
  `memory-store.*` scopes (`rbx-permissions`). Flushing a memory store wipes it: confirm first.
