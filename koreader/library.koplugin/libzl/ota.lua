-- Library does not update itself: replace the library.koplugin folder with the newer release.
-- This module keeps the small API the Z-Library parts expect.
local logger = require("libzl.log")

local Ota = {}

local function currentVersion(plugin_path)
    local ok, meta = pcall(dofile, (plugin_path or "") .. "_meta.lua")
    if ok and type(meta) == "table" and type(meta.version) == "string" then return meta.version end
    return "0.3.4"
end

function Ota.getCurrentPluginVersion(plugin_path) return currentVersion(plugin_path) end

function Ota.pendingRestartVersion() return nil end

function Ota.restartAction() end

function Ota.maybeNotifyUpdate() end

function Ota.startUpdateProcess(plugin_path)
    local InfoMessage = require("ui/widget/infomessage")
    local UIManager = require("ui/uimanager")
    logger.dbg("Library: update requested; manual replacement only")
    UIManager:show(InfoMessage:new{
        text = "Library is updated by replacing the plugins/library.koplugin folder with the newer release, then restarting KOReader.",
    })
end

return Ota
