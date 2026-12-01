# DataService sample

The complete razordata `DataService` that `SKILL.md` §2 describes, for razordata 0.1.3 on ChainLink's hooks. `chnlk-market` adds the purchase functions (`hasPurchase`, `grantPurchase`) to it, using the `profiles` table below.

On ChainLink's hooks: `playerAdded` runs in its own thread and may yield, and `playerRemoving` hooks are awaited at shutdown. No `close` hook is needed for profiles: razordata's own `BindToClose` releases them all within 25 s (`close` hooks share that window), and a second `Release` just returns `false`.

```lua
-- server/DataService.luau
local DataStoreService = use "DataStoreService"
local Players = use "Players"
local RunService = use "RunService"
local RazorData = use "razordata"
local Migrations = use "./data/Migrations" -- plain module, unit-testable (section 5)

export type Save = {
    coins: number,
    inventory: { string },
    settings: { music: boolean },
    purchases: { [string]: number }, -- PurchaseId -> os.time()
}

local TEMPLATE: Save = { coins = 0, inventory = {}, settings = { music = true }, purchases = {} }

mod.priority = -100 -- create the store before other Services' init

local store: any -- nil in Studio without DataStore access
local profiles: { [Player]: any } = {}
local releasing: { [string]: boolean } = {}
local closing: { [Player]: boolean } = {} -- final write started; get() returns nil
local unsaved: { [Player]: Save } = {} -- Studio only (section 8)

function mod:init()
    local name = if RunService:IsStudio() then "PlayerData-dev" else "PlayerData"
    if RunService:IsStudio() then
        -- One quick read fails at once without API access or in an unpublished place,
        -- where RazorData.new would error here and every load would retry for ~30 s.
        local ok, err = pcall(function()
            DataStoreService:GetDataStore(name):GetAsync("probe")
        end)
        if not ok then
            warn(`[DataService] No DataStore access in Studio; progress won't save: {err}`)
            return
        end
    end
    store = RazorData.new({
        Name = name,
        Template = TEMPLATE,
        Migrations = Migrations,
        LockTimeout = 600, -- default 1800 locks a crashed server's players out for 30 min
    })
end

-- Defaults in memory, never written (section 3). Never on a live server.
local function startUnsaved(player: Player)
    unsaved[player] = RazorData.Migrations.Reconcile({}, TEMPLATE) :: Save -- deep copy
    player:SetAttribute("DataUnsaved", true) -- the client shows "progress won't save"
end

local function release(profile: any)
    releasing[profile.Key] = true
    -- pcall: if Release ever threw, the key would stay "releasing" and never load here again.
    local ok, err = pcall(profile.Release, profile)
    if not ok then
        warn(`[DataService] Release {profile.Key} errored: {err}`)
    end
    releasing[profile.Key] = nil
end

-- Loads a key, never returning a profile that is still being released here.
local function load(key: string): (any?, string?)
    while true do
        while releasing[key] do
            task.wait()
        end
        local profile, err = store:LoadProfile(key)
        if not releasing[key] then
            return profile, err
        end
    end
end

function mod:playerAdded(player: Player)
    if not store then
        startUnsaved(player)
        return
    end
    local profile, err = load(tostring(player.UserId))
    if not profile then
        warn(`[DataService] {player.Name}: {err}`)
        if RunService:IsStudio() then
            startUnsaved(player)
        else
            player:Kick("Your data couldn't load. Please rejoin in a minute.")
        end
        return
    end
    if not player:IsDescendantOf(Players) then -- left while loading
        release(profile)
        return
    end
    profile:AddUserId(player.UserId)
    profile.Released:Connect(function(reason: string)
        if profiles[player] == profile then
            profiles[player] = nil
        end
        if reason == "LostLock" and player:IsDescendantOf(Players) then
            player:Kick("Your data was loaded on another server. Please rejoin.")
        end
    end)
    profiles[player] = profile
end

function mod:playerRemoving(player: Player)
    local profile = profiles[player]
    if profile and profile:IsActive() then
        -- Final changes (playtime etc.) go here. Then wait one frame so other Services'
        -- playerRemoving hooks make theirs: Release encodes the save as soon as it starts.
        task.wait()
        closing[player] = true -- a change from here on would be lost, so get() returns nil
        release(profile)
    end
    profiles[player] = nil
    closing[player] = nil
    unsaved[player] = nil
end

-- The loaded save, or nil while loading, after leaving, or if it failed to load.
function mod.get(player: Player): Save?
    local profile = profiles[player]
    if profile and profile:IsActive() and not closing[player] then
        return profile.Data :: Save
    end
    return unsaved[player]
end

-- Yields until the save has loaded; nil if the player left (a failed load kicks).
function mod.waitFor(player: Player): Save?
    while not profiles[player] and not unsaved[player] and player:IsDescendantOf(Players) do
        task.wait(0.1)
    end
    return mod.get(player)
end
```
