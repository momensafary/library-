-- Network for the Library layer: pages, forms, file downloads, with timeouts, redirects and cookies.
local http = require("socket.http")
local ltn12 = require("ltn12")
local socket = require("socket")
local socketutil = require("socketutil")
local DataStorage = require("datastorage")
local U = require("libsrc.util")
local Anna = require("libsrc.anna")

local Net = {}
Net.UA = "library.koplugin/0.3.4 (KOReader)"

local function origin_of(u) return U.origin(u) end

-- One request, no redirects. o: url, method, headers, body, block, total, max_bytes
-- Returns { code, headers, body, truncated } or nil, err
function Net.once(o)
    local chunks, size, truncated = {}, 0, false
    local sink = function(chunk)
        if chunk then
            size = size + #chunk
            if o.max_bytes and size > o.max_bytes then truncated = true; return nil, "toobig" end
            chunks[#chunks + 1] = chunk
        end
        return 1
    end
    local headers = { ["User-Agent"] = Net.UA, ["Accept"] = "*/*" }
    for k, v in pairs(o.headers or {}) do headers[k] = v end
    local req = { url = U.escape_loose(o.url), method = o.method or "GET", headers = headers, sink = sink, redirect = false }
    if o.body then
        headers["Content-Length"] = tostring(#o.body)
        req.source = ltn12.source.string(o.body)
    end
    socketutil:set_timeout(o.block or 15, o.total or 40)
    local ok, r1, r2 = pcall(function() return socket.skip(1, http.request(req)) end)
    socketutil:reset_timeout()
    if truncated then return { code = nil, headers = {}, body = table.concat(chunks), truncated = true } end
    if not ok then return nil, tostring(r1) end
    local code, rh = r1, r2
    if type(code) ~= "number" then
        local e = tostring(code or "no answer")
        if e:find("timeout", 1, true) then e = "The server did not answer in time." end
        return nil, e
    end
    return { code = code, headers = rh or {}, body = table.concat(chunks) }
end

-- GET/POST following up to 5 redirects. o.jar (table) is sent as Cookie and updated from Set-Cookie;
-- o.cookie is a fixed Cookie string. Cookies are not sent to another site than the first.
function Net.request(o)
    local url, method, body = o.url, o.method or "GET", o.body
    local start_origin = origin_of(url)
    local last
    for _ = 1, 6 do
        local h = {}
        for k, v in pairs(o.headers or {}) do h[k] = v end
        if origin_of(url) == start_origin then
            local ck = o.cookie
            if o.jar then ck = Anna.join_cookies(o.jar) end
            if ck and ck ~= "" then h["Cookie"] = ck end
        end
        if o.ua then h["User-Agent"] = o.ua end
        local r, err = Net.once({ url = url, method = method, headers = h, body = body, block = o.block, total = o.total, max_bytes = o.max_bytes })
        if not r then return nil, err end
        if o.jar and r.headers then Anna.merge_set_cookie(o.jar, r.headers["set-cookie"]) end
        r.url = url
        last = r
        if r.truncated then return r end
        if r.code and r.code >= 300 and r.code < 400 and r.headers.location then
            url = U.absolute(url, r.headers.location)
            if r.code ~= 307 and r.code ~= 308 then method, body = "GET", nil end
        else
            return r
        end
    end
    return last
end

-- The text of a page, or nil, message. blocked_msg is used when a browser check answers instead.
function Net.page(url, o)
    o = o or {}
    o.url = url
    local r, err = Net.request(o)
    if not r then return nil, err end
    if r.truncated then return nil, "That address is a file, not a page." end
    if Anna.is_challenge(r.body) then return nil, o.blocked_msg or "This site is showing a browser check that this app cannot pass." end
    if r.code >= 400 then return nil, "The site answered with an error (" .. r.code .. ")." end
    return r.body, nil, r
end

function Net.dir()
    local d = DataStorage:getDataDir() .. "/library_data"
    local lfs = require("libs/libkoreader-lfs")
    if lfs.attributes(d, "mode") ~= "directory" then lfs.mkdir(d) end
    return d
end

local function looks_like_page(head)
    local t = head:sub(1, 600):lower():gsub("^%s+", "")
    return t:find("^<!doctype") or t:find("^<html") or t:find("^<head") or t:find("^<body") or t:find("^<%?php")
end

-- Saves a file. o: cookie, ua, referer, block, total. Returns true, or nil, message.
-- Always writes library_data/last_download.txt (what was asked, what came back).
function Net.download(url, path, o)
    o = o or {}
    local f, ferr = io.open(path, "wb")
    if not f then return nil, "Cannot write the file: " .. tostring(ferr) end
    local head, got = "", 0
    local sink = function(chunk)
        if chunk then
            if #head < 600 then head = head .. chunk:sub(1, 600 - #head) end
            got = got + #chunk
            f:write(chunk)
        end
        return 1
    end
    local headers = { ["User-Agent"] = o.ua or Net.UA, ["Accept"] = "*/*" }
    if o.cookie and o.cookie ~= "" then headers["Cookie"] = o.cookie end
    if o.referer then headers["Referer"] = o.referer end
    socketutil:set_timeout(o.block or 20, o.total or 1800)
    local ok, code, rh = pcall(function()
        return socket.skip(1, http.request{ url = U.escape_loose(url), method = "GET", headers = headers, sink = sink, redirect = true })
    end)
    socketutil:reset_timeout()
    f:close()
    local status = ok and code or 0
    local ctype = (ok and type(rh) == "table" and rh["content-type"] or ""):lower()
    local note = io.open(Net.dir() .. "/last_download.txt", "w")
    if note then
        note:write(string.format("asked: %s\nstatus: %s\ncontent-type: %s\nbytes: %d\nfirst bytes:\n%s\n", url, tostring(status), ctype, got, (head:gsub("[%c]", " "))))
        note:close()
    end
    local function fail(msg) os.remove(path); return nil, msg end
    if not ok then return fail("Download failed: " .. tostring(code)) end
    if status ~= 200 then return fail("The site answered HTTP " .. tostring(status) .. " for the file (details in koreader/library_data/last_download.txt).") end
    if got == 0 then return fail("The server sent an empty file.") end
    if o.reject_pages ~= false and looks_like_page(head) then
        return fail("The address gave a web page instead of a file (details in koreader/library_data/last_download.txt).")
    end
    return true
end

return Net
