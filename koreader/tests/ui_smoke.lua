-- Runs the Library UI layer against stand-ins for KOReader's widgets, to catch runtime mistakes
-- (wrong names, nil fields, broken flows). Run from koreader/library.koplugin:  texlua ../tests/ui_smoke.lua
package.path = "./?.lua;" .. package.path
local P = package.preload
local fails = 0
local function check(n, c, x) print((c and "ok   " or "FAIL ") .. n .. (x and (" - " .. tostring(x)) or "")); if not c then fails = fails + 1 end end

-- tiny JSON
local json = {}
local function enc(v)
    local t = type(v)
    if t == "table" then
        if #v > 0 or next(v) == nil then local o = {} for i, x in ipairs(v) do o[i] = enc(x) end return "[" .. table.concat(o, ",") .. "]" end
        local o = {} for k, x in pairs(v) do o[#o + 1] = string.format("%q", k) .. ":" .. enc(x) end return "{" .. table.concat(o, ",") .. "}"
    elseif t == "string" then return '"' .. v:gsub('[\\"]', "\\%0"):gsub("\n", "\\n") .. '"'
    else return tostring(v) end
end
json.encode = enc
function json.decode(s)
    local pos = 1
    local function ws() pos = s:find("%S", pos) or #s + 1 end
    local val
    local function str() local out = {} pos = pos + 1
        while true do local c = s:sub(pos, pos)
            if c == '"' then pos = pos + 1 break elseif c == "\\" then local n = s:sub(pos + 1, pos + 1); out[#out + 1] = (n == "n") and "\n" or n; pos = pos + 2
            else out[#out + 1] = c; pos = pos + 1 end end
        return table.concat(out) end
    function val() ws(); local c = s:sub(pos, pos)
        if c == "{" then local t = {} pos = pos + 1 ws() if s:sub(pos, pos) == "}" then pos = pos + 1 return t end
            while true do ws() local k = str() ws() pos = pos + 1 t[k] = val() ws() local d = s:sub(pos, pos) pos = pos + 1 if d == "}" then return t end end
        elseif c == "[" then local t = {} pos = pos + 1 ws() if s:sub(pos, pos) == "]" then pos = pos + 1 return t end
            while true do t[#t + 1] = val() ws() local d = s:sub(pos, pos) pos = pos + 1 if d == "]" then return t end end
        elseif c == '"' then return str()
        else local w = s:match("^[%w%.%-+]+", pos); pos = pos + #w; if w == "true" then return true elseif w == "false" then return false elseif w == "null" then return nil end return tonumber(w) end
    end
    return val()
end
P["json"] = function() return json end

-- scheduler: run things at once, in order
local queue = {}
local UIManager = { shown = {} }
function UIManager:show(w) self.shown[#self.shown + 1] = w end
function UIManager:close(w) for i, x in ipairs(self.shown) do if x == w then table.remove(self.shown, i) break end end end
function UIManager:scheduleIn(_, fn) queue[#queue + 1] = fn end
function UIManager:nextTick(fn) queue[#queue + 1] = fn end
function UIManager:setDirty() end
local function drain() local n = 0 while #queue > 0 and n < 200000 do local f = table.remove(queue, 1) f() n = n + 1 end end
P["ui/uimanager"] = function() return UIManager end
local function widget() local W = {} W.__index = W function W:new(o) o = o or {} return setmetatable(o, W) end return W end
local Menu = widget()
function Menu:switchItemTable(t, items) self.title, self.item_table = t, items end
P["ui/widget/menu"] = function() return Menu end
local Input = widget() function Input:getInputText() return self.input end function Input:onShowKeyboard() end
P["ui/widget/inputdialog"] = function() return Input end
local Multi = widget() function Multi:getFields() local r = {} for i, f in ipairs(self.fields) do r[i] = f.text end return r end function Multi:onShowKeyboard() end
P["ui/widget/multiinputdialog"] = function() return Multi end
P["ui/widget/buttondialog"] = function() return widget() end
P["ui/widget/textviewer"] = function() return widget() end
P["ui/widget/confirmbox"] = function() return widget() end
P["ui/network/manager"] = function() return { runWhenOnline = function(_, fn) fn() end } end
P["device"] = function() return { screen = { getWidth = function() return 600 end, getHeight = function() return 800 end } } end
P["logger"] = function() return { dbg = function() end, info = function() end, warn = function() end, err = function() end } end
P["datastorage"] = function() return { getDataDir = function() return "/tmp/kodata" end } end
os.execute("mkdir -p /tmp/kodata/library_data")
P["libs/libkoreader-lfs"] = function() return { attributes = function(p, m) local f = io.open(p, "r") if f then f:close() return m == "mode" and "directory" or {} end end, mkdir = function() end } end
P["dispatcher"] = function() return { registerAction = function() end } end
-- Config stand-in (in memory)
local store = {}
local Config = { getSetting = function(k, d) local v = store[k] if v == nil then return d end return v end, saveSetting = function(k, v) store[k] = v end,
    getDownloadDir = function() return "/tmp/kodata/dl" end, getAuthorFolders = function() return false end, getCategories = function() return {} end }
P["libzl.config"] = function() return Config end
local msgs = {}
local Ui = { showInfoMessage = function(t) msgs[#msgs + 1] = "info:" .. t end, showErrorMessage = function(t) msgs[#msgs + 1] = "err:" .. t end,
    showLoadingMessage = function(t) return { t } end, closeMessage = function() end,
    confirmOpenBook = function(fn, _, _, on_open, on_close) on_close(false, nil) end }
P["libzl.ui"] = function() return Ui end
-- network stand-in: a small fake islamport + anna
local U = require("libsrc.util")
local SITE = {}
local ROOT = "http://www.islamport.com/kindle/"
local function D(p) return ROOT .. "?dir=.//" .. p end
local function key(u) local pu = U.split_url(U.escape_loose(u)) return pu.path:gsub("//+", "/") .. "|" .. (U.query_param(u, "dir") or "") end
SITE[key(ROOT)] = '<a href="' .. D("Lib") .. '">Lib</a>'
local list = {}
for i = 1, 6 do list[#list + 1] = '<a href="' .. D("Lib/Book" .. i) .. '">Book' .. i .. '</a>' end
SITE[key(D("Lib"))] = table.concat(list)
for i = 1, 6 do
    SITE[key(D("Lib/Book" .. i))] = '<a href=".//Lib/Book' .. i .. '/Book' .. i .. '.azw3">Book' .. i .. '.azw3</a><a href=".//Lib/Book' .. i .. '/Book' .. i .. '.opf">Book' .. i .. '.opf</a>'
    SITE[key(ROOT .. ".//Lib/Book" .. i .. "/Book" .. i .. ".opf")] = "<dc:creator>Author " .. (i % 2) .. "</dc:creator>"
end
local Net = {}
function Net.page(url) local b = SITE[key(url)] if b then return b end
    if url:find("annas%-archive") and url:find("search") then return '<h3><a href="/books/1-x">Atomic Habits</a></h3><div>James Clear · 2018 · PDF · 5.9 MB · Books catalog</div>' end
    if url:find("annas%-archive") then return '<h3><a href="/books/9-y">Deep Work</a></h3><div>Cal Newport · 2016 · EPUB · 1.4 MB</div>' end
    return nil, "no such page" end
function Net.request(o) return { code = 200, headers = {}, body = "{}", url = o.url } end
function Net.download() return nil, "stub" end
function Net.dir() return "/tmp/kodata/library_data" end
P["libsrc.net"] = function() return Net end
package.loaded["libsrc.net"] = nil

local L = require("libsrc.library")
local Plugin = {}
function Plugin:addToMainMenu(items) items.zlibrary_main = { sub_item_table = { { text = "Search", callback = function() end }, { text = "Settings", sub_item_table = { { text = "Server", callback = function() end } } } } } end
L.install(Plugin)
local plugin = setmetatable({}, { __index = Plugin })

local items = {}
plugin:addToMainMenu(items)
check("main menu entry", items.library_main and items.library_main.text == "Library")
local sub = items.library_main.sub_item_table_func()
check("main menu holds sources", #sub >= 5, #sub)
local function top() return UIManager.shown[#UIManager.shown] end
local function press(menu, label) for _, it in ipairs(menu.item_table) do if it.text and it.text:find(label, 1, true) then it.callback(it) drain() return it end end error("no item " .. label) end

L.home(plugin); drain()
check("home shown", top() and top().title == "Library")
press(top(), "Z-Library"); check("z-library opens the original menu", top().title == "Z-Library" and #top().item_table >= 2)
press(top(), "Settings"); check("nested z menu", top().title:find("Settings", 1, true) ~= nil, top().title)
plugin.nav:close(); L.home(plugin); drain()
press(top(), "Anna's Archive"); check("anna menu", top().title == "Anna's Archive")
for _, lbl in ipairs({ "Featured" }) do press(top(), lbl) end
check("anna featured list", top().title:find("featured", 1, true) ~= nil and #top().item_table >= 2, top().title)
plugin.nav:close(); L.anna_menu(plugin); drain()
check("anna menu has sign-in items", #top().item_table >= 8)
plugin.nav:close(); L.settings_menu(plugin); drain()
check("settings menu", #top().item_table >= 4)
check("ai helper is not in the settings menu", not pcall(press, top(), "AI helper"))
plugin.nav:close(); L.home(plugin); drain()
press(top(), "Arabic Kindle Books"); check("folder source opens", top().title == "Arabic Kindle Books", top().title)
press(top(), "Lib"); check("sub folder opens", top().title == "Lib")
local before = #top().item_table
check("book folders listed", before >= 7, before)
plugin.nav:close()
-- index: build names, then authors (the job runs through the stub scheduler)
local src = L.source("islamport")
check("islamport is a default source", src ~= nil and src.index_opf == true)
src.index_depth = 2
L.index_build(plugin, "islamport"); drain()
local idx = require("libsrc.store").load("islamport")
check("index saved", idx and #idx.entries >= 6, idx and #idx.entries)
local withauthor = 0
for _, e in ipairs(idx and idx.entries or {}) do if e.k == "b" and e.a and e.a ~= "" then withauthor = withauthor + 1 end end
check("authors read from .opf", withauthor == 6, withauthor)
plugin.nav = plugin.nav or L.new_nav()
L.folder_search(plugin, src); drain()
check("search asks for a word", top() and top().input ~= nil)
-- run the search the way the dialog would
local Index = require("libsrc.index")
check("search by author finds books", #Index.search(idx, "Author 1") == 3, #Index.search(idx, "Author 1"))
L.index_menu(plugin, "islamport"); drain()
check("index menu", top().title == "Index" and #top().item_table >= 4, top().title .. " " .. #top().item_table)
print(fails == 0 and "ALL OK" or (fails .. " FAILED"))
os.exit(fails == 0 and 0 or 1)
