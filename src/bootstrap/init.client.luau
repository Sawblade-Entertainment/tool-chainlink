--!strict
--!native
--!optimize 2
-- Client Bootstrapper
-- Requires every child ModuleScript and drives its lifecycle:
--   :init()                          -- called once on every module before any :start()
--   :start()                         -- called once after every module has finished :init()
--   :step(time, dt)                  -- RunService.Stepped (before physics)
--   :beat(dt)                        -- RunService.Heartbeat (after physics)
--   :draw(dt)                        -- RunService.RenderStepped (before each frame renders)
--   :input(input, gameProcessed, phase)  -- UserInputService Began / Ended / Changed
--       phase is "began" | "ended" | "changed"
--
-- In Studio only, for play tests:
--   :devStart(preset)                -- after every :init(), before any :start(), when
--                                       ReplicatedStorage has a ChainLinkDevStart attribute:
--                                       a JSON object, passed decoded
--   dev = { name = function(...) end } -- commands for whoever drives the play test:
--                                       ReplicatedStorage.ChainLinkDev:Invoke("Module.name", ...)
--                                       (with no arguments it lists them)
--
-- Optional: a module can define a numeric `priority` field.
-- Lower numbers run first (default 0).

local HttpService = game:GetService("HttpService")
local ReplicatedStorage = game:GetService("ReplicatedStorage")
local RunService = game:GetService("RunService")
local UserInputService = game:GetService("UserInputService")

local LOG_PREFIX = "[ CLIENT ]"
local DEV_START_ATTRIBUTE = "ChainLinkDevStart"
local DEV_FUNCTION_NAME = "ChainLinkDev"
local DEV_PARENT: Instance = ReplicatedStorage -- made on this client, so it exists only here

type Module = { [any]: any }
type Entry = { name: string, module: Module, priority: number }

local entries: { Entry } = {}

-- Require every child ModuleScript
for _, child in script:GetChildren() do
    if not child:IsA("ModuleScript") then
        continue
    end

    local ok, result = pcall(require, child)
    if not ok then
        warn(`{LOG_PREFIX} Failed to require {child.Name}: {result}`)
        continue
    end

    if type(result) ~= "table" then
        warn(`{LOG_PREFIX} {child.Name} did not return a table; skipping`)
        continue
    end

    table.insert(entries, {
        name = child.Name,
        module = result,
        priority = tonumber(result.priority) or 0,
    })
end

-- Sort by priority, then by name so the order is deterministic
table.sort(entries, function(a, b)
    if a.priority ~= b.priority then
        return a.priority < b.priority
    end
    return a.name < b.name
end)

-- Safely call a method on a module if it exists
local function call(entry: Entry, method: string, ...: any): boolean
    local fn = entry.module[method]
    if type(fn) ~= "function" then
        return true
    end

    local ok, err = pcall(fn, entry.module, ...)
    if not ok then
        warn(`{LOG_PREFIX} {entry.name}:{method} errored: {err}`)
    end
    return ok
end

-- Build a list of modules that implement a given method (avoids per-frame lookups)
local function collect(method: string): { Entry }
    local list = {}
    for _, entry in entries do
        if type(entry.module[method]) == "function" then
            table.insert(list, entry)
        end
    end
    return list
end

-- INIT: synchronous, in order. A failed init excludes that module from the rest.
local initialized: { Entry } = {}
for _, entry in entries do
    if call(entry, "init") then
        table.insert(initialized, entry)
    end
end
entries = initialized

-- DEV HOOKS: for play tests, and Studio only. Outside Studio none of this runs.
local function devHooks()
    -- A start preset: the JSON object in the ChainLinkDevStart attribute of
    -- ReplicatedStorage, set before the play test starts.
    local raw = ReplicatedStorage:GetAttribute(DEV_START_ATTRIBUTE)
    if type(raw) == "string" and raw ~= "" then
        local ok, preset = pcall(HttpService.JSONDecode, HttpService, raw)
        if ok and type(preset) == "table" then
            print(`{LOG_PREFIX} Dev start preset: {raw}`)
            for _, entry in entries do
                call(entry, "devStart", preset)
            end
        else
            warn(`{LOG_PREFIX} {DEV_START_ATTRIBUTE} is not a JSON object, so it is ignored: {raw}`)
        end
    elseif raw ~= nil and raw ~= "" then
        warn(`{LOG_PREFIX} {DEV_START_ATTRIBUTE} must be a string of JSON, so it is ignored`)
    end

    -- Dev commands: every function in a module's `dev` table, called by name
    -- through a BindableFunction. They are looked up on each call, so a
    -- command added after init works too.
    local function commandNames(): { string }
        local names = {}
        for _, entry in entries do
            local dev = entry.module.dev
            if type(dev) == "table" then
                for name, fn in dev do
                    if type(name) == "string" and type(fn) == "function" then
                        table.insert(names, `{entry.name}.{name}`)
                    end
                end
            end
        end
        table.sort(names)
        return names
    end

    local hasCommands = false
    for _, entry in entries do
        if type(entry.module.dev) == "table" then
            hasCommands = true
            break
        end
    end
    if not hasCommands then
        return
    end

    local stale = DEV_PARENT:FindFirstChild(DEV_FUNCTION_NAME)
    if stale then
        stale:Destroy()
    end
    local bindable = Instance.new("BindableFunction")
    bindable.Name = DEV_FUNCTION_NAME
    bindable.OnInvoke = function(command: any, ...: any): ...any
        if command == nil then
            return commandNames()
        end
        if type(command) == "string" then
            local moduleName, name = string.match(command, "^(.+)%.([^%.]+)$")
            for _, entry in entries do
                if entry.name == moduleName then
                    local dev = entry.module.dev
                    local fn = if type(dev) == "table" then dev[name] else nil
                    if type(fn) == "function" then
                        return fn(...)
                    end
                end
            end
        end
        error(`no dev command "{tostring(command)}"; there are: {table.concat(commandNames(), ", ")}`, 0)
    end
    bindable.Parent = DEV_PARENT
end

if RunService:IsStudio() then
    devHooks()
end

-- START: each in its own thread so a yielding start doesn't block the others
for _, entry in entries do
    if type(entry.module.start) == "function" then
        task.spawn(call, entry, "start")
    end
end

-- Per-frame / event hooks
local stepList = collect("step")
local beatList = collect("beat")
local drawList = collect("draw")
local inputList = collect("input")

if #stepList > 0 then
    RunService.Stepped:Connect(function(time: number, dt: number)
        for _, entry in stepList do
            call(entry, "step", time, dt)
        end
    end)
end

if #beatList > 0 then
    RunService.Heartbeat:Connect(function(dt: number)
        for _, entry in beatList do
            call(entry, "beat", dt)
        end
    end)
end

if #drawList > 0 then
    RunService.RenderStepped:Connect(function(dt: number)
        for _, entry in drawList do
            call(entry, "draw", dt)
        end
    end)
end

if #inputList > 0 then
    local function dispatch(phase: string)
        return function(input: InputObject, gameProcessed: boolean)
            for _, entry in inputList do
                call(entry, "input", input, gameProcessed, phase)
            end
        end
    end

    UserInputService.InputBegan:Connect(dispatch("began"))
    UserInputService.InputEnded:Connect(dispatch("ended"))
    UserInputService.InputChanged:Connect(dispatch("changed"))
end

print(`{LOG_PREFIX} Loaded {#entries} module(s)`)