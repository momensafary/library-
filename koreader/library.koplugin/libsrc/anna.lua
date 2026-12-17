-- Anna's Archive: reading its pages (search results, book pages, sign-in forms) and following the
-- download links. Pure Lua; the network part lives in libsrc/net.lua.
local U = require("libsrc.util")

local Anna = {}

Anna.DEFAULT_BASE = "https://annas-archive.is"
Anna.SEEDS = { "https://annas-archive.is", "https://annas-archive.gl", "https://annas-archive.li", "https://annas-archive.se",
    "https://annas-archive.in", "https://annas-archive.pm", "https://annas-archive.org", "https://annas-archive.pk",
    "https://annas-archive.gd", "https://annas-archive.vg" }

Anna.MSG_CHECK = "Anna's Archive is showing a browser check. Open Library > Anna's Archive > Browser cookies and paste the cookies from your computer's browser (or load them from anna_cookie.txt), or try another server."

local EXTS = { PDF = true, EPUB = true, MOBI = true, AZW3 = true, AZW = true, DJVU = true, FB2 = true, TXT = true,
    RTF = true, CBZ = true, CBR = true, DOCX = true, DOC = true }

local MARKERS = { "just a moment", "cf-chl", "challenge-platform", "ddos-guard", "diamwall", "checking your browser",
    "attention required", "enable javascript and cookies" }

function Anna.is_challenge(body)
    local head = body:sub(1, 6000):lower()
    if not (head:find("<html", 1, true) or head:find("<!doctype", 1, true)) then return false end
    for _, m in ipairs(MARKERS) do if head:find(m, 1, true) then return true end end
    return false
end

local function is_year(t) return t:match("^%d%d%d%d$") and (t:sub(1, 2) == "19" or t:sub(1, 2) == "20") end
local function is_size(t) return t:match("^%d[%d.,]*%s?[KMGT]?B$") ~= nil end

local function parse_meta(line, b)
    local toks = {}
    for tok in (line .. " · "):gmatch("(.-) · ") do toks[#toks + 1] = tok end
    if #toks < 2 then return end
    if b.author == "" or b.author == "Unknown author" then b.author = toks[1] end
    for i = 2, #toks do
        local t = toks[i]:gsub("^%s+", ""):gsub("%s+$", "")
        if is_year(t) then b.year = t
        elseif EXTS[t:upper()] then b.format = t:lower()
        elseif is_size(t) and t ~= "1 B" and t ~= "0 B" then b.size = t end
    end
end

-- Search results / front page: a heading link to /books/<slug>, then the meta line.
function Anna.parse_list(body)
    body = U.strip_scripts(body)
    local low = body:lower()
    local order, ents = {}, {}
    local pos = 1
    while true do
        local s = low:find("<a[%s]", pos)
        if not s then break end
        local te = body:find(">", s, true)
        if not te then break end
        local tag = body:sub(s, te)
        pos = te + 1
        local href = U.attr(tag, "href")
        local slug = href:match("/books/([^\"#?]+)")
        if slug then
            local before = low:sub(math.max(1, s - 120), s - 1)
            local h = nil
            local i = 0
            while true do
                local a = before:find("<h", i + 1, true)
                if not a then break end
                h = a; i = a
            end
            local is_head = h ~= nil and not before:sub(h):find("</h", 1, true)
            local e = ents[slug]
            if not e then e = { first = s, head = nil }; ents[slug] = e; order[#order + 1] = slug end
            if is_head and not e.head then e.head = s end
        end
    end
    local out = {}
    for idx, slug in ipairs(order) do
        local e = ents[slug]
        local start = e.head or e.first
        local stop = #body
        if order[idx + 1] then stop = ents[order[idx + 1]].first - 1 end
        if stop < start then stop = #body end
        local seg = body:sub(start, math.min(stop, start + 4000))
        local lines = U.lines_of(seg)
        local b = { id = slug, title = lines[1] or "", author = "Unknown author", kind = "book", format = "", year = "",
            size = "", publisher = "", description = "" }
        for li = 2, #lines do
            local l = lines[li]
            if l:find(" · ", 1, true) and b.format == "" and b.year == "" and b.size == "" then
                parse_meta(l, b)
            elseif l:sub(1, 10) == "Publisher:" then
                b.publisher = l:sub(11):gsub("^%s+", "")
            elseif b.description == "" and #l > 60 then
                b.description = l
            end
        end
        if b.title ~= "" then out[#out + 1] = b end
    end
    return out
end

local function value_after(lines, label)
    for i, l in ipairs(lines) do
        if l == label and lines[i + 1] then return lines[i + 1] end
    end
    return ""
end

function Anna.parse_details(body, slug)
    local b = { id = slug, kind = "book", author = "Unknown author", title = "", format = "", year = "", size = "", lang = "" }
    for prop, content in body:gmatch('<meta[^>]-property="og:(%a+)"[^>]-content="([^"]*)"') do
        content = U.html_unescape(content)
        if prop == "title" and b.title == "" then
            content = content:gsub("%s+|%s+[^|]*$", "")
            local author = content:match("^.*%sby%s(.+)$")
            if author then b.author = author; content = content:match("^(.*)%sby%s") end
            b.title = content
        end
    end
    local lines = U.lines_of(U.strip_scripts(body))
    for _, l in ipairs(lines) do
        if l:find(" · ", 1, true) and #l < 200 and b.format == "" then
            local first = true
            for tok in (l .. " · "):gmatch("(.-) · ") do
                tok = tok:gsub("^%s+", ""):gsub("%s+$", "")
                if is_year(tok) then b.year = tok
                elseif EXTS[tok:upper()] then b.format = tok:lower()
                elseif is_size(tok) then b.size = tok end
                if first then b.lang = tok; first = false end
            end
            if b.format == "" then b.lang = "" end
        end
    end
    b.publisher = value_after(lines, "Publisher")
    b.pages = value_after(lines, "Pages")
    b.identifier = value_after(lines, "ISBN")
    b.md5 = body:match("%f[%w]" .. string.rep("%x", 32) .. "%f[%W]")
    return b
end

-- Forms ------------------------------------------------------------------------------------------
function Anna.parse_forms(page)
    page = U.strip_scripts(page)
    local low = page:lower()
    local forms, pos = {}, 1
    while true do
        local s = low:find("<form[%s>]", pos)
        if not s then break end
        local te = page:find(">", s, true)
        local ce = low:find("</form>", te or s, true)
        if not te or not ce then break end
        local open = page:sub(s, te)
        local inner = page:sub(te + 1, ce - 1)
        local f = { action = U.attr(open, "action"), method = (U.attr(open, "method") ~= "" and U.attr(open, "method") or "GET"):upper(),
            inputs = {} }
        local il = inner:lower()
        local ip = 1
        while true do
            local a = il:find("<input[%s>]", ip) or nil
            local b2 = il:find("<button[%s>]", ip) or nil
            local st = a and (b2 and math.min(a, b2) or a) or b2
            if not st then break end
            local e2 = inner:find(">", st, true)
            if not e2 then break end
            local tag = inner:sub(st, e2)
            ip = e2 + 1
            local typ = U.attr(tag, "type"):lower()
            if typ == "" and il:sub(st, st + 5) == "<input" then typ = "text" end
            f.inputs[#f.inputs + 1] = { name = U.attr(tag, "name"), type = typ, value = U.attr(tag, "value"),
                hint = (U.attr(tag, "placeholder") .. " " .. U.attr(tag, "id") .. " " .. U.attr(tag, "autocomplete")):lower() }
        end
        forms[#forms + 1] = f
        pos = ce + 7
    end
    return forms
end

local function textish(t) return t == "text" or t == "password" or t == "search" or t == "" end

-- mode "key": the secret-key form; otherwise the e-mail + password form. Returns form, input1, input2.
function Anna.pick_login_form(forms, mode)
    for _, f in ipairs(forms) do
        if mode == "key" then
            for _, i in ipairs(f.inputs) do
                local n = (i.name .. " " .. i.hint):lower()
                if i.name ~= "" and textish(i.type) and (n:find("key", 1, true) or n:find("secret", 1, true))
                    and not n:find("email", 1, true) then
                    return f, i
                end
            end
        else
            local em, pw
            for _, i in ipairs(f.inputs) do
                local n = (i.name .. " " .. i.hint):lower()
                if i.name ~= "" and (i.type == "email" or n:find("email", 1, true)) then em = em or i end
                if i.name ~= "" and i.type == "password" and not n:find("key", 1, true) then pw = pw or i end
            end
            if em and pw then return f, em, pw end
        end
    end
    return nil
end

Anna.LOGIN_MARKERS = { "log in with secret key", "secret key login", "log in with email" }
function Anna.looks_signed_out(page)
    local l = page:lower()
    for _, m in ipairs(Anna.LOGIN_MARKERS) do if l:find(m, 1, true) then return true end end
    return false
end

-- Cookies ----------------------------------------------------------------------------------------
function Anna.parse_cookie_string(s)
    local jar = {}
    for part in tostring(s or ""):gmatch("[^;]+") do
        local k, v = part:match("^%s*([^=%s]+)=(.*)$")
        if k then jar[k] = v end
    end
    return jar
end

function Anna.join_cookies(jar)
    local keys = {}
    for k in pairs(jar) do keys[#keys + 1] = k end
    table.sort(keys)
    local parts = {}
    for _, k in ipairs(keys) do parts[#parts + 1] = k .. "=" .. jar[k] end
    return table.concat(parts, "; ")
end

local COOKIE_ATTRS = { path = true, domain = true, expires = true, ["max-age"] = true, secure = true, httponly = true,
    samesite = true, priority = true, partitioned = true }
-- LuaSocket joins repeated Set-Cookie headers with ", ": split on the commas that start a new name=value.
function Anna.merge_set_cookie(jar, header)
    if type(header) ~= "string" or header == "" then return end
    local pieces, cur = {}, 1
    for pos in header:gmatch("(),%s*[^=;,%s]+=") do
        pieces[#pieces + 1] = header:sub(cur, pos - 1)
        cur = pos + 1
    end
    pieces[#pieces + 1] = header:sub(cur)
    for _, piece in ipairs(pieces) do
        local first = piece:match("^%s*([^;]*)")
        local k, v = first:match("^([^=%s]+)=(.*)$")
        if k and not COOKIE_ATTRS[k:lower()] then
            local low = piece:lower()
            if v == "" or low:find("max%-age=0") or low:find("expires=thu, 01 jan 1970", 1, true) then jar[k] = nil
            else jar[k] = v end
        end
    end
end

-- Download links ---------------------------------------------------------------------------------
local BAD = { "/account", "/login", "/register", "/search", "/donate", "/faq", "mailto:", "javascript:", "/blog", "/contact",
    "/datasets", "/torrents", "/llm", "/copyright", "/categories", "/volunteering" }
local BOOK_EXT = { azw3 = 1, azw = 1, epub = 1, mobi = 1, pdf = 1, txt = 1, fb2 = 1, djvu = 1, djv = 1, cbz = 1, cbr = 1,
    rtf = 1, doc = 1, docx = 1, kfx = 1, prc = 1 }

function Anna.download_candidates(page, page_url)
    local out, seen = {}, {}
    for href, inner in U.anchors(U.strip_scripts(page)) do
        local lowh = href:lower()
        local bad = href == "" or href:sub(1, 1) == "#"
        for _, b in ipairs(BAD) do if lowh:find(b, 1, true) then bad = true; break end end
        if not bad then
            local full = U.absolute(U.escape_loose(page_url), U.escape_loose(href))
            if not seen[full] then
                seen[full] = true
                local label = U.text_of(inner):lower()
                local low = full:lower()
                local path = low:gsub("[?#].*$", "")
                local score = 0
                if BOOK_EXT[U.ext_of(path)] then score = score + 60 end
                if low:find("/fast_download", 1, true) or low:find("/fast-download", 1, true) then score = score + 50 end
                if low:find("/download", 1, true) or low:find("/dl/", 1, true) or low:find("/get/", 1, true) then score = score + 30 end
                if low:find("/slow_download", 1, true) or low:find("/slow-download", 1, true) then score = score + 20 end
                if label:find("download", 1, true) or label:find("fast", 1, true) or label:find("slow", 1, true)
                    or label:find("partner", 1, true) or label:find("mirror", 1, true) or label:find("direct", 1, true) then
                    score = score + 15
                end
                if label:find("fast", 1, true) then score = score + 10 end
                if score > 0 then out[#out + 1] = { url = full, score = score, order = #out } end
            end
        end
    end
    table.sort(out, function(a, b) if a.score ~= b.score then return a.score > b.score end return a.order < b.order end)
    return out
end

function Anna.search_url(base, q, page, ext, order)
    local parts = { "q=" .. U.urlencode(q) }
    if page and page > 1 then parts[#parts + 1] = "page=" .. page end
    if ext and ext ~= "" then parts[#parts + 1] = "ext=" .. U.urlencode(ext:lower()) end
    if order == "titleA" then parts[#parts + 1] = "sort=title" elseif order == "filesizeA" then parts[#parts + 1] = "sort=smallest" end
    return base .. "/search?" .. table.concat(parts, "&")
end

return Anna
