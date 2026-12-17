-- The Library layer of library.koplugin: a source picker over Z-Library (the full original plugin), Anna's
-- Archive, and any folder-style website the reader adds, with an index for searching those websites.
local UIManager = require("ui/uimanager")
local Menu = require("ui/widget/menu")
local InputDialog = require("ui/widget/inputdialog")
local MultiInputDialog = require("ui/widget/multiinputdialog")
local ButtonDialog = require("ui/widget/buttondialog")
local TextViewer = require("ui/widget/textviewer")
local NetworkMgr = require("ui/network/manager")
local Screen = require("device").screen
local logger = require("logger")
local json = require("json")
local Config = require("libzl.config")
local Ui = require("libzl.ui")
local U = require("libsrc.util")
local Folder = require("libsrc.folder")
local Index = require("libsrc.index")
local Anna = require("libsrc.anna")
local AI = require("libsrc.ai")
local Net = require("libsrc.net")
local Store = require("libsrc.store")

local unpack = unpack or table.unpack

local L = {}
L.VERSION = "0.3.4"

-- Settings ---------------------------------------------------------------------------------------
local DEFAULT_SOURCES = {
    { id = "islamport", name = "Arabic Kindle Books", url = "http://www.islamport.com/kindle/", index_books = true,
      index_authors = true, index_opf = true, index_depth = 2, author_level = 0, configured = true },
}

function L.sources()
    local s = Config.getSetting("library_sources", nil)
    if type(s) == "table" then
        for _, x in ipairs(s) do -- sources saved by an earlier version
            if not x.configured and x.url and x.url:find("islamport.com/kindle", 1, true) then
                x.index_books, x.index_authors, x.index_opf, x.index_depth, x.author_level, x.configured = true, true, true, 2, 0, true
            end
            if not x.index_books and not x.index_authors and not x.index_opf then x.index_books = true end
            if not x.index_depth or x.index_depth == 0 then x.index_depth = 2 end
        end
    end
    if type(s) ~= "table" then
        s = {}
        for i, d in ipairs(DEFAULT_SOURCES) do s[i] = d end
        Config.saveSetting("library_sources", s)
    end
    return s
end

function L.save_sources(s) Config.saveSetting("library_sources", s) end

function L.source(id)
    for _, s in ipairs(L.sources()) do if s.id == id then return s end end
end

function L.anna()
    local a = Config.getSetting("library_anna", nil)
    if type(a) ~= "table" then a = {} end
    a.base = (a.base and a.base ~= "") and a.base:gsub("/+$", "") or Anna.DEFAULT_BASE
    return a
end
function L.save_anna(a) Config.saveSetting("library_anna", a) end

function L.aiconf()
    local a = Config.getSetting("library_ai", nil)
    if type(a) ~= "table" then a = {} end
    a.keys, a.models = a.keys or {}, a.models or {}
    return a
end
function L.save_ai(a) Config.saveSetting("library_ai", a) end

local function msg(t) Ui.showInfoMessage(t) end
local function err(t) Ui.showErrorMessage(t) end

-- Formats chosen for searches in Anna's Archive and folder sources ("epub", "pdf" ...). Empty = every format.
local FORMAT_CHOICES = { "epub", "pdf", "mobi", "azw3", "azw", "txt", "djvu", "fb2", "cbz" }
function L.formats() local f = Config.getSetting("library_formats", nil); return type(f) == "table" and f or {} end

-- Keeps books having one of the chosen formats; entries with no format shown (folders, unknown) stay.
function L.filter_formats(list)
    local f = L.formats()
    if #f == 0 then return list end
    local want = {}
    for _, x in ipairs(f) do want[x] = true end
    local out = {}
    for _, b in ipairs(list) do
        local fm = (b.format or ""):lower()
        if fm == "" then out[#out + 1] = b
        else
            for part in fm:gmatch("[^,%s]+") do
                if want[part] then out[#out + 1] = b; break end
            end
        end
    end
    return out
end

function L.formats_menu(self)
    self.nav:show("Formats", function()
        local items = { { text = "Only these formats are kept in Anna's Archive and folder results. None chosen = all formats." } }
        local cur = {}
        for _, x in ipairs(L.formats()) do cur[x] = true end
        for _, fmt in ipairs(FORMAT_CHOICES) do
            items[#items + 1] = { text = (cur[fmt] and "☑ " or "☐ ") .. fmt:upper(), callback = function()
                cur[fmt] = not cur[fmt]
                local out = {}
                for _, x in ipairs(FORMAT_CHOICES) do if cur[x] then out[#out + 1] = x end end
                Config.saveSetting("library_formats", out)
                self.nav:refresh()
            end }
        end
        return items
    end)
end

-- Small widgets -----------------------------------------------------------------------------------
local function ask(title, hint, value, on_ok, secret)
    local dlg
    dlg = InputDialog:new{
        title = title, input = value or "", input_hint = hint or "", text_type = secret and "password" or nil,
        buttons = { {
            { text = "Cancel", callback = function() UIManager:close(dlg) end },
            { text = "OK", is_enter_default = true, callback = function()
                local v = dlg:getInputText()
                UIManager:close(dlg)
                on_ok(v)
            end },
        } },
    }
    UIManager:show(dlg)
    dlg:onShowKeyboard()
end

local function ask_multi(title, fields, on_ok)
    local dlg
    dlg = MultiInputDialog:new{
        title = title, fields = fields,
        buttons = { {
            { text = "Cancel", callback = function() UIManager:close(dlg) end },
            { text = "OK", callback = function()
                local vals = dlg:getFields()
                UIManager:close(dlg)
                on_ok(vals)
            end },
        } },
    }
    UIManager:show(dlg)
    dlg:onShowKeyboard()
end

local function confirm(text, on_ok)
    local ConfirmBox = require("ui/widget/confirmbox")
    UIManager:show(ConfirmBox:new{ text = text, ok_callback = on_ok })
end

local function show_text(title, text)
    UIManager:show(TextViewer:new{ title = title, text = text })
end

-- Runs work() after a loading message is on screen (so it is not frozen), then done(result...).
local function busy(text, work, done)
    local m = Ui.showLoadingMessage(text)
    UIManager:scheduleIn(0.15, function()
        local res = { n = 0 }
        local function pack(...) res.n = select("#", ...); for i = 1, res.n do res[i] = (select(i, ...)) end end
        pack(pcall(work))
        Ui.closeMessage(m)
        if not res[1] then err("Something went wrong: " .. tostring(res[2])); return end
        done(unpack(res, 2, res.n))
    end)
end

local function online(fn) NetworkMgr:runWhenOnline(fn) end

-- Screens: a stack of menus ------------------------------------------------------------------------
local Nav = {}
Nav.__index = Nav
function L.new_nav() return setmetatable({ stack = {}, menu = nil }, Nav) end

local function open_menu(title, items, close_cb)
    local menu
    menu = Menu:new{
        title = title, item_table = items, is_borderless = true, is_popout = false, covers_fullscreen = true,
        width = Screen:getWidth(), height = Screen:getHeight(),
        onMenuSelect = function(_, item) if item.callback then item.callback(item) end return true end,
        close_callback = close_cb,
    }
    UIManager:show(menu)
    return menu
end

function Nav:render()
    local top = self.stack[#self.stack]
    if not top then return end
    local items = {}
    if #self.stack > 1 then items[1] = { text = "‹ Back", callback = function() self:back() end } end
    for _, it in ipairs(top.build()) do items[#items + 1] = it end
    if self.menu then UIManager:close(self.menu) end
    self.menu = open_menu(top.title, items, function() self.stack, self.menu = {}, nil end)
end

function Nav:show(title, build) self.stack[#self.stack + 1] = { title = title, build = build }; self:render() end
function Nav:refresh() self:render() end
function Nav:back()
    table.remove(self.stack)
    if #self.stack == 0 then
        if self.menu then UIManager:close(self.menu); self.menu = nil end
    else
        self:render()
    end
end
function Nav:close() self.stack = {}; if self.menu then UIManager:close(self.menu); self.menu = nil end end

-- A KOReader main-menu table (text, callback, sub_item_table, checked_func ...) as one of our screens.
local function menu_items_from(tbl, nav)
    local items = {}
    for _, it in ipairs(tbl or {}) do
        local text = it.text
        if it.text_func then local ok, t = pcall(it.text_func); if ok then text = t end end
        if it.checked_func then
            local ok, c = pcall(it.checked_func)
            text = ((ok and c) and "☑ " or "☐ ") .. tostring(text)
        end
        local entry = { text = tostring(text or "?") }
        local sub = it.sub_item_table
        if not sub and it.sub_item_table_func then local ok, t = pcall(it.sub_item_table_func); if ok then sub = t end end
        if sub then
            entry.text = entry.text .. "  ›"
            entry.callback = function() nav:show(entry.text:gsub("%s+›$", ""), function() return menu_items_from(sub, nav) end) end
        elseif it.callback then
            entry.callback = function()
                local ok, e = pcall(it.callback, nil)
                if not ok then err(tostring(e)) end
                if it.checked_func or it.keep_menu_open then nav:refresh() end
            end
        end
        if it.enabled_func then
            local ok, en = pcall(it.enabled_func)
            if ok and not en then entry.dim = true; entry.callback = nil end
        end
        items[#items + 1] = entry
    end
    return items
end

-- Jobs: work done one small step at a time, with a box that shows progress and can stop it ------------
-- step(job) does one unit of work and returns true when finished. finish(stopped) runs at the end.
function L.run_job(self, title, step, finish)
    local job = { text = "Starting...", stopped = false }
    local dlg
    local function draw()
        if dlg then UIManager:close(dlg) end
        dlg = ButtonDialog:new{
            title = title .. "\n" .. job.text, title_align = "center",
            buttons = { { { text = "Stop", callback = function() job.stopped = true end } } },
        }
        UIManager:show(dlg)
    end
    local last = 0
    local function tick()
        if job.stopped then
            if dlg then UIManager:close(dlg) end
            finish(true)
            return
        end
        local ok, done = pcall(step, job)
        if not ok then
            if dlg then UIManager:close(dlg) end
            err("Stopped: " .. tostring(done))
            finish(true)
            return
        end
        if done then
            if dlg then UIManager:close(dlg) end
            finish(false)
            return
        end
        local now = os.time()
        if now ~= last then last = now; draw() end
        UIManager:scheduleIn(0.05, tick)
    end
    draw()
    UIManager:scheduleIn(0.1, tick)
end

-- Downloads ----------------------------------------------------------------------------------------
local function file_into(path, target)
    -- target: nil or { name, sub } as chosen in Ui.confirmOpenBook
    if not target then return path end
    local lfs = require("libs/libkoreader-lfs")
    local dir = path:match("^(.*)/[^/]*$")
    local dest = dir .. "/" .. U.sanitize(target.name)
    if target.sub then dest = dest .. "/" .. U.sanitize(target.sub) end
    local function mk(p)
        local cur = ""
        for part in p:gmatch("[^/]+") do cur = cur .. "/" .. part; if lfs.attributes(cur, "mode") ~= "directory" then lfs.mkdir(cur) end end
    end
    mk(dest)
    local final = dest .. "/" .. path:match("[^/]*$")
    if os.rename(path, final) then return final end
    return path
end

local function refresh_file_manager()
    UIManager:nextTick(function()
        local FM = require("apps/filemanager/filemanager")
        if FM.instance then FM.instance:onRefresh(); UIManager:setDirty(FM.instance, "ui") end
    end)
end

-- spec: url, title, author, ext, cookie, ua, referer
function L.download(self, spec)
    online(function()
        local ext = (spec.ext or ""):lower()
        if ext == "" then ext = U.ext_of(spec.url:gsub("[?#].*$", "")) end
        if ext == "" then ext = "bin" end
        local base = U.sanitize(spec.title or "book")
        if spec.author and spec.author ~= "" and spec.author ~= "Unknown author" then base = base .. " - " .. U.sanitize(spec.author) end
        if #base > 150 then base = base:sub(1, 150) end
        local dir = Config.getDownloadDir()
        if Config.getAuthorFolders() and spec.author and spec.author ~= "" then dir = dir .. "/" .. U.sanitize(spec.author:sub(1, 80)) end
        local lfs = require("libs/libkoreader-lfs")
        local cur = ""
        for part in dir:gmatch("[^/]+") do cur = cur .. "/" .. part; if lfs.attributes(cur, "mode") ~= "directory" then lfs.mkdir(cur) end end
        local filename = base .. "." .. ext
        local path = dir .. "/" .. filename
        local n = 2
        while lfs.attributes(path, "mode") do path = dir .. "/" .. base .. " (" .. n .. ")." .. ext; n = n + 1 end
        local part = path .. ".part"
        local m = Ui.showLoadingMessage("Downloading " .. filename .. " ...")
        UIManager:scheduleIn(0.15, function()
            local ok, e = Net.download(spec.url, part, { cookie = spec.cookie, ua = spec.ua, referer = spec.referer })
            Ui.closeMessage(m)
            if not ok then os.remove(part); err(e or "Download failed."); return end
            os.rename(part, path)
            Ui.confirmOpenBook(filename, false, false, function(_, target)
                local final = file_into(path, target)
                local ReaderUI = require("apps/reader/readerui")
                if self.nav then self.nav:close() end
                ReaderUI:showReader(final)
            end, function(_, target)
                file_into(path, target)
                refresh_file_manager()
            end, Config.getCategories())
        end)
    end)
end

-- Anna's Archive -------------------------------------------------------------------------------------
local function anna_opts()
    local a = L.anna()
    return { cookie = a.cookie, ua = (a.ua and a.ua ~= "") and a.ua or nil, blocked_msg = Anna.MSG_CHECK, block = 15, total = 40 }
end

-- Reads a page of the current Anna's Archive server; when that server is unreachable or shows a browser check,
-- a few other known servers are tried and the one that answers becomes the current server.
local function anna_get(path, tkey_unused)
    local a = L.anna()
    local o = anna_opts()
    local body, e, r = Net.page(a.base .. path, o)
    if body then return body, nil, r end
    if not a.autoswitch then
        return nil, (a.base:gsub("^https?://", "")) .. ": " .. tostring(e) .. " (Anna's Archive menu > Check all servers, or turn on switching servers automatically.)"
    end
    if e and (e:find("browser check", 1, true) or e:find("answer", 1, true) or e:find("host", 1, true) or e:find("timeout", 1, true)
        or e:find("refused", 1, true) or e:find("resolve", 1, true) or e:find("connect", 1, true)) then
        local tried = 0
        for _, seed in ipairs(Anna.SEEDS) do
            if seed ~= a.base then
                tried = tried + 1
                if tried > 4 then break end
                local b2, _, r2 = Net.page(seed .. path, o)
                if b2 then a.base = seed; L.save_anna(a); return b2, nil, r2 end
            end
        end
    end
    return nil, e
end

function L.anna_search(self, q, page)
    online(function()
        local a = L.anna()
        local order = Config.getSetting("zlibrary_search_order", "")
        busy("Searching Anna's Archive...", function()
            local body, e = anna_get(Anna.search_url("", q, page, nil, order))
            if not body then return nil, e end
            local books = L.filter_formats(Anna.parse_list(body))
            if #books == 0 then
                local f = io.open(Store.dir() .. "/last_anna_search.html", "w")
                if f then f:write(body:sub(1, 300000)); f:close() end
            end
            return books, nil, body:find("page=" .. (page + 1), 1, true) ~= nil
        end, function(books, e, more)
            if not books then err(e or "Search failed."); return end
            if #books == 0 then msg("Nothing found. (If this keeps happening the page was saved as koreader/library_data/last_anna_search.html.)"); return end
            self.nav:show("Anna's Archive: " .. q, function()
                local items = {}
                for _, b in ipairs(books) do
                    items[#items + 1] = { text = b.title .. (b.author ~= "Unknown author" and ("  -  " .. b.author) or ""),
                        mandatory = (b.format or ""):upper() .. (b.size ~= "" and (" " .. b.size) or ""), callback = function() L.anna_book(self, b) end }
                end
                if more then items[#items + 1] = { text = "Next page ›", callback = function() self.nav:back(); L.anna_search(self, q, page + 1) end } end
                return items
            end)
        end)
    end)
end

function L.anna_featured(self)
    online(function()
        local a = L.anna()
        busy("Loading...", function()
            local body, e = anna_get("/")
            if not body then return nil, e end
            return Anna.parse_list(body)
        end, function(books, e)
            if not books then err(e or "Could not load."); return end
            self.nav:show("Anna's Archive: featured", function()
                local items = {}
                for _, b in ipairs(books) do
                    items[#items + 1] = { text = b.title, mandatory = (b.format or ""):upper(), callback = function() L.anna_book(self, b) end }
                end
                return items
            end)
        end)
    end)
end

function L.anna_book(self, b)
    local dlg
    local text = b.title .. "\n" .. (b.author ~= "Unknown author" and b.author or "") .. "\n" ..
        table.concat({ (b.format or ""):upper(), b.size or "", b.year or "" }, "  ")
    local buttons = { {
        { text = "Download", callback = function() UIManager:close(dlg); L.anna_download(self, b) end },
        { text = "Details", callback = function() UIManager:close(dlg); L.anna_details(self, b) end },
    }, { { text = "Close", callback = function() UIManager:close(dlg) end } } }
    if b.description and b.description ~= "" then
        table.insert(buttons, 1, { { text = "Description", callback = function() show_text(b.title, b.description) end } })
    end
    dlg = ButtonDialog:new{ title = text, title_align = "center", buttons = buttons }
    UIManager:show(dlg)
end

function L.anna_details(self, b)
    online(function()
        local a = L.anna()
        busy("Loading the book page...", function()
            local body, e = anna_get("/books/" .. b.id)
            if not body then return nil, e end
            return Anna.parse_details(body, b.id)
        end, function(d, e)
            if not d then err(e or "Could not load."); return end
            local function row(k, v) return (v and v ~= "") and (k .. ": " .. v .. "\n") or "" end
            show_text(d.title ~= "" and d.title or b.title,
                row("Author", d.author ~= "Unknown author" and d.author or "") .. row("Year", d.year) .. row("Publisher", d.publisher) ..
                row("Pages", d.pages) .. row("ISBN", d.identifier) .. row("Language", d.lang) .. row("Format", (d.format or ""):upper()) .. row("Size", d.size))
        end)
    end)
end

-- The page's download links, followed hop by hop with the saved cookie, to the real file.
function L.anna_resolve(b)
    local a = L.anna()
    local opts = anna_opts()
    local body, e = anna_get("/books/" .. b.id)
    if not body then return nil, e end
    a = L.anna() -- the server may have switched
    local page_url = a.base .. "/books/" .. b.id
    if a.key and a.key ~= "" then
        local md5 = body:match("%f[%w]" .. string.rep("%x", 32) .. "%f[%W]")
        if md5 then
            local r = Net.request{ url = a.base .. "/dyn/api/fast_download.json?md5=" .. md5 .. "&key=" .. U.urlencode(a.key), block = 15, total = 30 }
            if r and r.body then
                local ok, d = pcall(json.decode, r.body)
                if ok and type(d) == "table" and d.download_url then return d.download_url end
            end
        end
    end
    local tried = {}
    local cur_body, cur_url = body, page_url
    for _ = 1, 5 do
        local next_url
        for _, c in ipairs(Anna.download_candidates(cur_body, cur_url)) do
            if not tried[c.url] then next_url = c.url; break end
        end
        if not next_url then break end
        tried[next_url] = true
        local r = Net.request{ url = next_url, cookie = opts.cookie, ua = opts.ua, max_bytes = 1200000, block = 15, total = 40 }
        if r then
            if r.truncated then return r.url or next_url end
            local ct = (r.headers["content-type"] or ""):lower()
            if r.code == 200 and ct ~= "" and not ct:find("text/html", 1, true) then return r.url or next_url end
            if r.code == 200 and r.body ~= "" then
                if Anna.is_challenge(r.body) then return nil, Anna.MSG_CHECK end
                cur_body, cur_url = r.body, r.url or next_url
            end
        end
    end
    return nil, "Anna's Archive gave no direct file for this book. If you are not signed in, sign in under Library > Anna's Archive; otherwise try another source."
end

function L.anna_download(self, b)
    online(function()
        local a = L.anna()
        busy("Finding the file...", function() return L.anna_resolve(b) end, function(url, e)
            if not url then err(e or "No file found."); return end
            L.download(self, { url = url, title = b.title, author = b.author, ext = b.format, cookie = a.cookie,
                ua = (a.ua and a.ua ~= "") and a.ua or nil, referer = a.base .. "/" })
        end)
    end)
end

-- sign-in -------------------------------------------------------------------------------------------
function L.anna_login(self, mode, key, email, pass)
    online(function()
        local a = L.anna()
        busy("Signing in...", function()
            local jar = Anna.parse_cookie_string(a.cookie)
            local o = anna_opts()
            o.jar, o.cookie = jar, nil
            local page, e = Net.page(a.base .. "/account", o)
            if not page then return nil, e end
            local form, in1, in2 = Anna.pick_login_form(Anna.parse_forms(page), mode)
            if not form then
                local f = io.open(Store.dir() .. "/last_anna_account.html", "w")
                if f then f:write(page:sub(1, 300000)); f:close() end
                return nil, "Could not find the sign-in form (the page was saved as koreader/library_data/last_anna_account.html). Use Browser cookies instead."
            end
            local parts = {}
            for _, i in ipairs(form.inputs) do
                if i.name ~= "" and i.type ~= "submit" and i.type ~= "button" and i.type ~= "checkbox" and i.type ~= "radio"
                    and i.name ~= in1.name and not (in2 and i.name == in2.name) then
                    parts[#parts + 1] = U.urlencode(i.name) .. "=" .. U.urlencode(i.value)
                end
            end
            if mode == "key" then parts[#parts + 1] = U.urlencode(in1.name) .. "=" .. U.urlencode(key)
            else
                parts[#parts + 1] = U.urlencode(in1.name) .. "=" .. U.urlencode(email)
                parts[#parts + 1] = U.urlencode(in2.name) .. "=" .. U.urlencode(pass)
            end
            local target = (form.action ~= "" and U.absolute(a.base .. "/account", form.action)) or (a.base .. "/account")
            local r
            if form.method == "POST" then
                r = Net.request{ url = target, method = "POST", body = table.concat(parts, "&"), jar = jar, ua = o.ua,
                    headers = { ["Content-Type"] = "application/x-www-form-urlencoded", Referer = a.base .. "/account", Origin = a.base }, block = 15, total = 40 }
            else
                r = Net.request{ url = target .. "?" .. table.concat(parts, "&"), jar = jar, ua = o.ua, block = 15, total = 40 }
            end
            if not r then return nil, "No answer from the site." end
            if r.body and Anna.is_challenge(r.body) then return nil, Anna.MSG_CHECK end
            local after = Net.page(a.base .. "/account", { jar = jar, ua = o.ua, blocked_msg = Anna.MSG_CHECK })
            if not after or Anna.looks_signed_out(after) or next(jar) == nil then
                return nil, "Anna's Archive did not accept that sign-in. Check the key, or the e-mail and password. (Google sign-in cannot be done here: use Browser cookies.)"
            end
            a.cookie = Anna.join_cookies(jar)
            L.save_anna(a)
            return true
        end, function(ok, e)
            if not ok then err(e or "Sign-in failed."); return end
            msg("Signed in to Anna's Archive.")
        end)
    end)
end

function L.anna_verify(self)
    online(function()
        local a = L.anna()
        if not a.cookie or a.cookie == "" then msg("No cookies saved yet."); return end
        busy("Checking...", function()
            local page, e = Net.page(a.base .. "/account", anna_opts())
            if not page then return nil, e end
            return not Anna.looks_signed_out(page)
        end, function(signed, e)
            if signed == nil then err(e or "Could not check."); return end
            msg(signed and "Signed in." or "The saved cookies are not signed in (or have expired).")
        end)
    end)
end

function L.anna_cookie_dialog(self)
    local a = L.anna()
    ask_multi("Browser cookies", {
        { text = a.cookie or "", hint = "Cookie header (name=value; name=value ...)" },
        { text = a.ua or "", hint = "User-agent of that browser (optional)" },
    }, function(vals)
        local a2 = L.anna()
        a2.cookie = (vals[1] or ""):gsub("^%s*[Cc]ookie:%s*", ""):gsub("^%s+", ""):gsub("%s+$", "")
        a2.ua = (vals[2] or ""):gsub("^%s+", ""):gsub("%s+$", "")
        L.save_anna(a2)
        msg("Saved.")
    end)
end

function L.anna_cookie_file(self)
    local t = Store.read_file("anna_cookie.txt")
    if not t then err("No file found. Copy anna_cookie.txt into koreader/library_data/ (first line the cookie, optional line \"User-Agent: ...\").") return end
    local cookie, ua
    for line in t:gmatch("[^\r\n]+") do
        line = line:gsub("^%s+", ""):gsub("%s+$", "")
        local low = line:lower()
        if line == "" then
        elseif low:sub(1, 11) == "user-agent:" then ua = line:sub(12):gsub("^%s+", "")
        elseif low:sub(1, 7) == "cookie:" then cookie = line:sub(8):gsub("^%s+", "")
        elseif not cookie then cookie = line end
    end
    if not cookie or cookie == "" then err("The file has no cookie line."); return end
    local a = L.anna()
    a.cookie = cookie
    if ua then a.ua = ua end
    L.save_anna(a)
    msg("Cookies loaded from the file.")
end

function L.anna_servers(self)
    online(function()
        local a = L.anna()
        local results, i = {}, 0
        local seeds = {}
        for _, s in ipairs(Anna.SEEDS) do seeds[#seeds + 1] = s end
        L.run_job(self, "Checking Anna's Archive servers", function(job)
            i = i + 1
            local url = seeds[i]
            if not url then return true end
            job.text = url
            local r = Net.request{ url = url .. "/", cookie = a.cookie, ua = a.ua ~= "" and a.ua or nil, max_bytes = 300000, block = 8, total = 12 }
            local st = "down"
            if r then
                if r.truncated then st = "ok"
                elseif r.body and Anna.is_challenge(r.body) then st = "check"
                elseif r.code == 200 and r.body:lower():find("anna", 1, true) then st = "ok"
                elseif r.code and r.code >= 300 and r.code < 400 then st = "ok" end
            end
            results[#results + 1] = { url = url, status = st }
            return false
        end, function()
            self.nav:show("Anna's Archive servers", function()
                local items = {}
                for _, r in ipairs(results) do
                    items[#items + 1] = { text = r.url, mandatory = r.status == "ok" and "answers" or (r.status == "check" and "browser check" or "down"),
                        callback = function()
                            local a2 = L.anna(); a2.base = r.url; L.save_anna(a2); msg("Using " .. r.url); self.nav:back()
                        end }
                end
                return items
            end)
        end)
    end)
end

function L.anna_menu(self)
    self.nav:show("Anna's Archive", function()
        local a = L.anna()
        return {
            { text = "Search", callback = function() ask("Search Anna's Archive", "Title, author or ISBN", "", function(q) if q ~= "" then L.anna_search(self, q, 1) end end) end },
            { text = "Featured", callback = function() L.anna_featured(self) end },
            { text = "Server: " .. a.base, callback = function()
                ask("Server address", "https://annas-archive.is", a.base, function(v)
                    local a2 = L.anna(); v = v:gsub("/+$", ""); if v ~= "" and not v:find("^https?://") then v = "https://" .. v end
                    a2.base = v; L.save_anna(a2); self.nav:refresh()
                end)
            end },
            { text = "Switch to another server by itself when this one fails", mandatory = a.autoswitch and "on" or "off", callback = function()
                local a2 = L.anna(); a2.autoswitch = not a2.autoswitch; L.save_anna(a2); self.nav:refresh() end },
            { text = "Formats: " .. (#L.formats() > 0 and table.concat(L.formats(), ", ") or "all"), callback = function() L.formats_menu(self) end },
            { text = "Check all servers", callback = function() L.anna_servers(self) end },
            { text = "Sign in with secret key", callback = function() ask("Secret key", "", "", function(k) if k ~= "" then L.anna_login(self, "key", k) end end, true) end },
            { text = "Sign in with e-mail and password", callback = function()
                ask_multi("E-mail sign-in", { { text = "", hint = "E-mail" }, { text = "", hint = "Password", text_type = "password" } },
                    function(v) if (v[1] or "") ~= "" and (v[2] or "") ~= "" then L.anna_login(self, "email", nil, v[1], v[2]) end end)
            end },
            { text = "Browser cookies (Google sign-in, browser check)", callback = function() L.anna_cookie_dialog(self) end },
            { text = "Load cookies from koreader/library_data/anna_cookie.txt", callback = function() L.anna_cookie_file(self) end },
            { text = "Check that I am signed in", callback = function() L.anna_verify(self) end },
            { text = "Sign out (forget cookies)", callback = function() local a2 = L.anna(); a2.cookie = nil; L.save_anna(a2); msg("Cookies forgotten.") end },
            { text = "Member key (fast downloads): " .. ((a.key and a.key ~= "") and "saved" or "none"), callback = function()
                ask("Member secret key", "", "", function(k) local a2 = L.anna(); a2.key = k; L.save_anna(a2); self.nav:refresh() end, true)
            end },
        }
    end)
end

-- Folder sources ---------------------------------------------------------------------------------------
local page_cache = {}
local function folder_fetch(url)
    local c = page_cache[url]
    if c and os.time() - c.at < 300 then return c.body end
    local body, e = Net.page(url, { block = 15, total = 40 })
    if body then page_cache[url] = { body = body, at = os.time() } end
    return body, e
end

local function entry_item(self, src, e)
    local fmt = e.format and e.format ~= "" and e.format:upper():gsub(",", " ") or nil
    if e.ctype == "author" then
        return { text = e.title, mandatory = (e.count or 0) .. " books", callback = function() L.folder_author(self, src, e.title) end }
    elseif e.kind == "folder" then
        local text = e.title .. ((e.author and e.author ~= "") and ("  -  " .. e.author) or "")
        return { text = text, mandatory = fmt or "›", callback = function() L.folder_open(self, src, e.url, e.title) end }
    else
        return { text = e.title, mandatory = fmt, callback = function() L.folder_file(self, src, e) end }
    end
end

function L.folder_file(self, src, e)
    local dlg
    dlg = ButtonDialog:new{
        title = e.title .. "\n" .. (e.format or ""):upper(), title_align = "center",
        buttons = { { { text = "Download", callback = function() UIManager:close(dlg)
            L.download(self, { url = e.url, title = e.title, author = e.author, ext = e.format }) end },
            { text = "Close", callback = function() UIManager:close(dlg) end } } },
    }
    UIManager:show(dlg)
end

function L.folder_open(self, src, url, title)
    online(function()
        busy("Opening...", function()
            local body, e = folder_fetch(url)
            if not body then return nil, e end
            return Folder.parse(body, url, src.url)
        end, function(entries, e)
            if not entries then err(e or "Could not open."); return end
            local filter = ""
            self.nav:show(title or src.name, function()
                local items = {
                    { text = "Filter this folder by name" .. (filter ~= "" and (": " .. filter) or ""), callback = function()
                        ask("Filter this folder", "", filter, function(v) filter = v; self.nav:refresh() end) end },
                    { text = "Search the whole source (index)", callback = function() L.folder_search(self, src) end },
                    { text = "Authors", callback = function() L.folder_authors(self, src) end },
                    { text = "Formats: " .. (#L.formats() > 0 and table.concat(L.formats(), ", ") or "all"), callback = function() L.formats_menu(self) end },
                    { text = "Index options", callback = function() L.index_menu(self, src.id) end },
                }
                local f = U.norm(filter)
                for _, e2 in ipairs(L.filter_formats(entries)) do
                    if f == "" or U.norm(e2.title):find(f, 1, true) then
                        e2.src = src.id
                        items[#items + 1] = entry_item(self, src, e2)
                    end
                end
                return items
            end)
        end)
    end)
end

function L.folder_results(self, src, title, hits)
    self.nav:show(title, function()
        local items = {}
        hits = L.filter_formats(hits)
        for i = 1, math.min(#hits, 1500) do items[#items + 1] = entry_item(self, src, hits[i]) end
        if #hits > 1500 then items[#items + 1] = { text = "Showing the first 1500 of " .. #hits .. ". Refine the search." } end
        if #hits == 0 then items[1] = { text = "Nothing found." } end
        return items
    end)
end

function L.folder_search(self, src)
    local idx = Store.load(src.id)
    if not idx then
        confirm("This source has not been indexed yet. Build the index now (books" .. ((src.index_opf or src.index_authors) and " and authors" or "") .. ")?",
            function() L.index_build(self, src.id) end)
        return
    end
    ask("Search " .. src.name, "Book or author name", "", function(q)
        if q == "" then return end
        L.folder_results(self, src, "Results: " .. q, Index.search(idx, q, "", ""))
    end)
end

function L.folder_authors(self, src)
    local idx = Store.load(src.id)
    if not idx then confirm("This source has not been indexed yet. Build the index now?", function() L.index_build(self, src.id) end); return end
    L.folder_results(self, src, "Authors", Index.search(idx, "", "", "authors"))
end

function L.folder_author(self, src, name)
    local idx = Store.load(src.id)
    if idx then L.folder_results(self, src, name, Index.search(idx, "", name, "")) end
end

-- Index ----------------------------------------------------------------------------------------------------
local function persist_src(src)
    local list = L.sources()
    for i, s in ipairs(list) do if s.id == src.id then list[i] = src end end
    L.save_sources(list)
end

function L.index_build(self, id)
    local src = L.source(id)
    if not src then return end
    src.index_books, src.index_authors, src.index_opf, src.author_level = true, true, true, 0 -- book names and author names only
    persist_src(src)
    online(function()
        local fetch = function(url) return folder_fetch(url) end
        local c = Index.new_crawler(src, fetch)
        L.run_job(self, "Reading the book names of " .. src.name, function(job)
            local done = c:step()
            job.text = string.format("%d pages, %d books found", c.pages, #c.entries)
            return done
        end, function(stopped)
            local idx = c:finish()
            if #idx.entries == 0 then err(c.err or "Nothing was found. Open the source once to check that it lists folders."); return end
            Store.save(src.id, idx)
            src.index_count, src.indexed_at = #idx.entries, os.time()
            persist_src(src)
            if c.failed > 0 then msg(c.failed .. " pages could not be read; Update the index to try them again.") end
            if not stopped then
                L.index_authors(self, id, c.entries)
            else
                msg("Stopped. The book names found so far are kept; Update the index to continue.")
                self.nav:refresh()
            end
        end)
    end)
end

-- The author step: formats and the author from each book's .opf file; stop and continue any time.
function L.index_authors(self, id, entries)
    local src = L.source(id)
    if not src then return end
    local idx = entries == nil and Store.load(id) or nil
    if not entries and not idx then msg("Build the book index first."); return end
    entries = entries or idx.entries
    online(function()
        local au = Index.new_authors(src, entries, function(url) return folder_fetch(url) end)
        if au.total == 0 then msg("Every book was already read."); return end
        local since = 0
        L.run_job(self, "Reading authors of " .. src.name, function(job)
            local done = au:step()
            local d, t = au:progress()
            job.text = string.format("%d of %d books", d, t)
            since = since + 1
            if since >= 100 then since = 0; Store.save(src.id, au:finish()) end
            return done
        end, function(stopped)
            local out = au:finish()
            Store.save(src.id, out)
            src.index_count, src.indexed_at = #out.entries, os.time()
            persist_src(src)
            if au.no_opf then msg("This site has no author files; only book names are indexed.")
            else msg(stopped and "Stopped. Start again to continue where it stopped." or string.format("Done. %d items.", #out.entries)) end
            if self.nav then self.nav:refresh() end
        end)
    end)
end

-- AI -----------------------------------------------------------------------------------------------------
function L.ai_complete(prompt)
    local c = L.aiconf()
    local p = AI.provider(c.provider or "gemini")
    local key = c.keys[p.id]
    if not key or key == "" then return nil, "No API key saved for " .. p.name .. "." end
    local model = (c.models[p.id] and c.models[p.id] ~= "") and c.models[p.id] or p.models[1]
    local url, headers, body = AI.request(p, model, key, prompt, json.encode)
    local r, e = Net.request{ url = url, method = "POST", headers = headers, body = body, block = 20, total = 70 }
    if not r then return nil, e end
    local ok, d = pcall(json.decode, r.body)
    if not ok then return nil, p.name .. " sent an answer that could not be read (HTTP " .. tostring(r.code) .. ")." end
    local text, e2 = AI.extract(p, d)
    if not text then return nil, p.name .. ": " .. tostring(e2) end
    return text
end

function L.analyze(self, id, use_ai, apply, start)
    local src = L.source(id)
    if not src then return end
    online(function()
        busy("Looking at the site...", function()
            local stats, samples, e = Index.sample(src, function(u) return folder_fetch(u) end)
            if not stats then return nil, e end
            local sg = Index.heuristic(stats)
            local used_ai, ai_err = false, nil
            if use_ai then
                local text, e2 = L.ai_complete(AI.prompt(src, stats, samples))
                if text then
                    local s2, e3 = AI.parse_suggestion(text, json.decode)
                    if s2 then
                        s2.index_opf = sg.index_opf
                        if sg.index_opf then s2.index_authors = true end
                        sg, used_ai = s2, true
                    else ai_err = e3 end
                else ai_err = e2 end
            end
            return { stats = stats, sg = sg, used_ai = used_ai, ai_err = ai_err }
        end, function(res, e)
            if not res then err(e or "Could not analyze."); return end
            local sg = res.sg
            local lines = {}
            for _, s in ipairs(res.stats) do lines[#lines + 1] = string.format("Level %d: %d pages looked at, %d folders, %d files", s.level, s.pages, s.folders, s.files) end
            local text = table.concat(lines, "\n") .. string.format("\n\nSuggestion%s: read %d levels, %s%s.\n%s", res.used_ai and " (AI helper)" or "",
                sg.max_depth, sg.author_level > 0 and ("authors at level " .. sg.author_level) or "no author level",
                sg.index_opf and ", authors from .opf files" or "", sg.notes or "")
            if res.ai_err then text = text .. "\n\nAI helper: " .. res.ai_err end
            local function apply_it()
                src.index_books, src.index_authors, src.index_depth, src.author_level = true, sg.index_authors, sg.max_depth, sg.author_level
                src.index_opf = sg.index_opf or src.index_opf
                persist_src(src)
            end
            if apply then
                apply_it()
                if start then L.index_build(self, id) end
            else
                confirm(text .. "\n\nUse this and build the index?", function() apply_it(); L.index_build(self, id) end)
            end
        end)
    end)
end

function L.index_menu(self, id)
    self.nav:show("Index", function()
        local src = L.source(id)
        if not src then return { { text = "This source is gone." } } end
        local function yn(v) return v and "on" or "off" end
        local function tog(label, key)
            return { text = label, mandatory = yn(src[key]), callback = function() src[key] = not src[key]; persist_src(src); self.nav:refresh() end }
        end
        local function num(label, key, lo, hi, default)
            return { text = label, mandatory = tostring(src[key] or default), callback = function()
                ask(label, lo .. "-" .. hi, tostring(src[key] or default), function(v)
                    src[key] = U.clamp(tonumber(v) or default, lo, hi); persist_src(src); self.nav:refresh()
                end)
            end }
        end
        local idx = Store.load(id)
        return {
            { text = idx and (#idx.entries .. " items indexed" .. (idx.partial and " (partial)" or "")) or "Not indexed yet" },
            { text = idx and "Update the index (books and authors)" or "Build the index (books and authors)", callback = function() L.index_build(self, id) end },
            { text = "Read authors (continue where it stopped)", callback = function() L.index_authors(self, id) end },
            { text = "Clear the index", callback = function() Store.delete(id); src.index_count = 0; persist_src(src); msg("Index cleared."); self.nav:refresh() end },
            { text = "Remove this source", callback = function()
                confirm("Remove " .. src.name .. " from Library?", function()
                    local list = L.sources()
                    for i, s2 in ipairs(list) do if s2.id == id then table.remove(list, i); break end end
                    L.save_sources(list); Store.delete(id); self.nav:back(); self.nav:back()
                end)
            end },
        }
    end)
end

function L.ai_menu(self)
    self.nav:show("AI helper (optional)", function()
        local c = L.aiconf()
        local cur = AI.provider(c.provider or "gemini")
        local items = {
            { text = "Nothing is sent anywhere unless a key is saved. Free tiers and model names change." },
        }
        for _, p in ipairs(AI.providers) do
            items[#items + 1] = { text = ((cur.id == p.id) and "● " or "○ ") .. p.name .. (p.free and "  (free tier)" or ""),
                mandatory = (c.keys[p.id] and c.keys[p.id] ~= "") and "key saved" or "",
                callback = function() local c2 = L.aiconf(); c2.provider = p.id; L.save_ai(c2); self.nav:refresh() end }
        end
        local model = (c.models[cur.id] and c.models[cur.id] ~= "") and c.models[cur.id] or cur.models[1]
        items[#items + 1] = { text = "Model: " .. model, callback = function()
            ask("Model for " .. cur.name, table.concat(cur.models, ", "), model, function(v)
                local c2 = L.aiconf(); c2.models[cur.id] = v; L.save_ai(c2); self.nav:refresh()
            end)
        end }
        items[#items + 1] = { text = "API key (type or paste)  -  " .. cur.where, callback = function()
            ask("API key for " .. cur.name, "", "", function(v)
                if v ~= "" then local c2 = L.aiconf(); c2.keys[cur.id] = v; L.save_ai(c2); self.nav:refresh() end
            end, true)
        end }
        items[#items + 1] = { text = "Load key from koreader/library_data/ai_key.txt", callback = function()
            local t = Store.read_file("ai_key_" .. cur.id .. ".txt") or Store.read_file("ai_key.txt")
            if not t then err("No file found. Put the key on the first line (optional lines provider=gemini and model=...)."); return end
            local prov, model2, key = cur.id, nil, nil
            for line in t:gmatch("[^\r\n]+") do
                line = line:gsub("^%s+", ""):gsub("%s+$", "")
                local low = line:lower()
                if line == "" or line:sub(1, 1) == "#" then
                elseif low:sub(1, 9) == "provider=" then prov = line:sub(10)
                elseif low:sub(1, 6) == "model=" then model2 = line:sub(7)
                elseif not key then key = line:gsub("^[Kk][Ee][Yy]=", "") end
            end
            if not key or key == "" then err("The file has no key in it."); return end
            local c2 = L.aiconf()
            c2.keys[prov] = key
            if model2 then c2.models[prov] = model2 end
            c2.provider = prov
            L.save_ai(c2)
            msg("Key loaded for " .. AI.provider(prov).name .. ".")
            self.nav:refresh()
        end }
        items[#items + 1] = { text = "Test", callback = function()
            online(function()
                busy("Testing...", function() return L.ai_complete("Reply with the single word OK.") end, function(text, e)
                    if text then msg("Works. The answer was: " .. text:sub(1, 80)) else err(e or "The test failed.") end
                end)
            end)
        end }
        items[#items + 1] = { text = "Remove the key for " .. cur.name, callback = function()
            local c2 = L.aiconf(); c2.keys[cur.id] = nil; L.save_ai(c2); self.nav:refresh()
        end }
        local auto = Config.getSetting("library_auto_index", true)
        items[#items + 1] = { text = "Look at and index new sources automatically", mandatory = auto and "on" or "off", callback = function()
            Config.saveSetting("library_auto_index", not auto); self.nav:refresh()
        end }
        return items
    end)
end

-- Sources, home, settings ----------------------------------------------------------------------------
function L.add_source(self)
    ask_multi("Add a source", { { text = "", hint = "Name" }, { text = "", hint = "Address, e.g. http://www.islamport.com/kindle/" } }, function(v)
        local name, url = (v[1] or ""):gsub("^%s+", ""):gsub("%s+$", ""), (v[2] or ""):gsub("^%s+", ""):gsub("%s+$", "")
        if name == "" or url == "" then err("Give the source a name and an address."); return end
        if not url:find("^https?://") then url = "http://" .. url end
        local src = { id = "s" .. tostring(os.time()), name = name, url = url, index_books = true, index_depth = 2, author_level = 0 }
        local list = L.sources()
        list[#list + 1] = src
        L.save_sources(list)
        msg("Source added. Open it, then Index options > Build the index to read its books and authors.")
    end)
end

function L.open_source(self, id)
    if id == "zlib" then
        self.nav:show("Z-Library", function() return menu_items_from(self._z_menu and self._z_menu.sub_item_table or {}, self.nav) end)
    elseif id == "anna" then
        L.anna_menu(self)
    else
        local src = L.source(id)
        if src then L.folder_open(self, src, src.url, src.name) end
    end
end

function L.settings_menu(self)
    self.nav:show("Library settings", function()
        local def = Config.getSetting("library_default_source", "")
        local name = def == "" and "ask every time" or (def == "zlib" and "Z-Library" or def == "anna" and "Anna's Archive" or (L.source(def) and L.source(def).name) or "ask every time")
        return {
            { text = "Open at start: " .. name, callback = function()
                self.nav:show("Open at start", function()
                    local items = { { text = (def == "" and "● " or "○ ") .. "Ask every time", callback = function() Config.saveSetting("library_default_source", ""); self.nav:back(); self.nav:refresh() end } }
                    local all = { { id = "zlib", name = "Z-Library" }, { id = "anna", name = "Anna's Archive" } }
                    for _, s in ipairs(L.sources()) do all[#all + 1] = s end
                    for _, s in ipairs(all) do
                        items[#items + 1] = { text = (def == s.id and "● " or "○ ") .. s.name, callback = function()
                            Config.saveSetting("library_default_source", s.id); self.nav:back(); self.nav:refresh() end }
                    end
                    return items
                end)
            end },
            { text = "Anna's Archive settings", callback = function() L.anna_menu(self) end },
            { text = "Z-Library settings", callback = function()
                local z = self._z_menu and self._z_menu.sub_item_table or {}
                self.nav:show("Z-Library", function() return menu_items_from(z, self.nav) end)
            end },
            { text = "About Library " .. L.VERSION, callback = function()
                show_text("About", "Library " .. L.VERSION .. "\n\nBrowse and download books from Z-Library (the zlibrary.koplugin 1.0.65 code, built in), Anna's Archive, and websites you add (with an index for searching them by book or author).\n\nSites change without notice; when a source stops working that is usually why. Please respect copyright law.")
            end },
        }
    end)
end

function L.home(self)
    self.nav = self.nav or L.new_nav()
    local def = Config.getSetting("library_default_source", "")
    if def ~= "" and (def == "zlib" or def == "anna" or L.source(def)) then
        L.open_source(self, def)
        return
    end
    self.nav:show("Library", function()
        local items = {
            { text = "Z-Library", mandatory = "›", callback = function() L.open_source(self, "zlib") end },
            { text = "Anna's Archive", mandatory = "›", callback = function() L.open_source(self, "anna") end },
        }
        for _, s in ipairs(L.sources()) do
            local idx = Store.load(s.id)
            items[#items + 1] = { text = s.name, mandatory = idx and (#idx.entries .. " indexed") or "not indexed", callback = function() L.open_source(self, s.id) end }
        end
        items[#items + 1] = { text = "+ Add a source", callback = function() L.add_source(self) end }
        items[#items + 1] = { text = "Settings", callback = function() L.settings_menu(self) end }
        return items
    end)
end

function L.install(Plugin)
    pcall(function()
        require("dispatcher"):registerAction("library_open", { category = "none", event = "LibraryOpen", title = "Library: open", general = true, filemanager = true })
    end)
    local orig_add = Plugin.addToMainMenu
    function Plugin:addToMainMenu(menu_items)
        local tmp = {}
        if orig_add then pcall(orig_add, self, tmp) end
        self._z_menu = tmp.zlibrary_main
        menu_items.library_main = {
            text = "Library",
            sorting_hint = "search",
            sub_item_table_func = function()
                self.nav = self.nav or L.new_nav()
                local items = {
                    { text = "Open Library", callback = function() L.home(self) end },
                    { text = "Z-Library", callback = function() L.open_source(self, "zlib") end },
                    { text = "Anna's Archive", callback = function() L.open_source(self, "anna") end },
                }
                for _, s in ipairs(L.sources()) do
                    items[#items + 1] = { text = s.name, callback = function() L.open_source(self, s.id) end }
                end
                items[#items + 1] = { text = "Add a source...", callback = function() L.add_source(self) end }
                items[#items + 1] = { text = "Library settings", callback = function() L.settings_menu(self) end }
                return items
            end,
        }
    end
    function Plugin:onLibraryOpen() L.home(self); return true end
end

return L
