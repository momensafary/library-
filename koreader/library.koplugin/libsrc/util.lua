-- Pure helpers (no KOReader dependencies, so they can be tested with a plain Lua).
local U = {}

local function pct(c) return string.format("%%%02X", c:byte()) end

function U.urlencode(s)
    return (tostring(s):gsub("[^%w%-_%.~]", pct))
end

-- Percent-encodes what a URL cannot hold (spaces, non-ASCII, quotes...), leaving existing %XX alone.
function U.escape_loose(s)
    s = tostring(s)
    s = s:gsub("[^\33-\126]", pct)
    s = s:gsub('["<>\\^`{|}]', pct)
    return s
end

function U.percent_decode(s)
    s = s:gsub("+", " ")
    return (s:gsub("%%(%x%x)", function(h) return string.char(tonumber(h, 16)) end))
end

-- UTF-8 -----------------------------------------------------------------------------------------
function U.char(cp)
    if cp < 0x80 then return string.char(cp) end
    if cp < 0x800 then return string.char(0xC0 + math.floor(cp / 0x40), 0x80 + cp % 0x40) end
    if cp < 0x10000 then
        return string.char(0xE0 + math.floor(cp / 0x1000), 0x80 + math.floor(cp / 0x40) % 0x40, 0x80 + cp % 0x40)
    end
    return string.char(0xF0 + math.floor(cp / 0x40000), 0x80 + math.floor(cp / 0x1000) % 0x40,
        0x80 + math.floor(cp / 0x40) % 0x40, 0x80 + cp % 0x40)
end

function U.cp(ch)
    local b = ch:byte(1)
    if b < 0x80 then return b end
    if b < 0xE0 then return (b - 0xC0) * 0x40 + (ch:byte(2) - 0x80) end
    if b < 0xF0 then return (b - 0xE0) * 0x1000 + (ch:byte(2) - 0x80) * 0x40 + (ch:byte(3) - 0x80) end
    return (b - 0xF0) * 0x40000 + (ch:byte(2) - 0x80) * 0x1000 + (ch:byte(3) - 0x80) * 0x40 + (ch:byte(4) - 0x80)
end

function U.chars(s)
    return s:gmatch("[%z\1-\127\194-\244][\128-\191]*")
end

-- Text for searching: lower case, Arabic marks and tatweel dropped, alef/ya/ta-marbuta forms merged,
-- Arabic-Indic digits turned into 0-9, everything that is not a letter or digit a single space.
function U.norm(s)
    local out = {}
    for ch in U.chars(tostring(s or "")) do
        local cp = U.cp(ch)
        local keep = nil
        if cp < 0x80 then
            if ch:match("%w") then keep = ch:lower() end
        else
            if cp == 0x640 or (cp >= 0x64B and cp <= 0x65F) or cp == 0x670 then
                keep = ""
            elseif cp == 0x622 or cp == 0x623 or cp == 0x625 or cp == 0x671 then keep = U.char(0x627)
            elseif cp == 0x649 or cp == 0x626 then keep = U.char(0x64A)
            elseif cp == 0x629 then keep = U.char(0x647)
            elseif cp >= 0x660 and cp <= 0x669 then keep = tostring(cp - 0x660)
            elseif cp >= 0x6F0 and cp <= 0x6F9 then keep = tostring(cp - 0x6F0)
            elseif (cp >= 0xA0 and cp <= 0xBF) or (cp >= 0x2000 and cp <= 0x206F) or (cp >= 0x3000 and cp <= 0x303F)
                or cp == 0x60C or cp == 0x61B or cp == 0x61F or cp == 0x6D4 or cp == 0xD7 or cp == 0xF7 then
                keep = nil
            else
                keep = ch
            end
        end
        out[#out + 1] = keep == nil and " " or keep
    end
    return (table.concat(out):gsub("%s+", " "):gsub("^ ", ""):gsub(" $", ""))
end

-- HTML ------------------------------------------------------------------------------------------
local ENT = { amp = "&", lt = "<", gt = ">", quot = '"', apos = "'", nbsp = " ", ndash = "-", mdash = "-", hellip = "..." }
function U.html_unescape(s)
    s = s:gsub("&#[xX](%x+);", function(h) return U.char(tonumber(h, 16)) end)
    s = s:gsub("&#(%d+);", function(d) return U.char(tonumber(d)) end)
    s = s:gsub("&(%a+);", function(n) return ENT[n] or ("&" .. n .. ";") end)
    return s
end

function U.strip_tags(s) return (s:gsub("<[^>]*>", " ")) end

function U.text_of(s)
    s = U.html_unescape(U.strip_tags(s))
    return (s:gsub("%s+", " "):gsub("^ ", ""):gsub(" $", ""))
end

function U.strip_scripts(s)
    s = s:gsub("<[sS][cC][rR][iI][pP][tT].-</[sS][cC][rR][iI][pP][tT]>", " ")
    s = s:gsub("<[sS][tT][yY][lL][eE].-</[sS][tT][yY][lL][eE]>", " ")
    return s
end

-- One line per element boundary.
function U.lines_of(markup)
    markup = markup:gsub("</", "\n</"):gsub("<[bB][rR]", "\n<br")
    local out = {}
    for piece in (markup:gsub("<[^>]*>", "\n") .. "\n"):gmatch("(.-)\n") do
        local l = U.html_unescape(piece):gsub("%s+", " "):gsub("^ ", ""):gsub(" $", "")
        if l ~= "" then out[#out + 1] = l end
    end
    return out
end

-- value of attribute `name` in an opening tag ("" when absent)
function U.attr(tag, name)
    local low = tag:lower()
    local s, e = low:find("[%s\"']" .. name .. "%s*=%s*")
    if not s then return "" end
    local rest = tag:sub(e + 1)
    local q = rest:sub(1, 1)
    if q == '"' or q == "'" then
        return U.html_unescape(rest:match("^" .. q .. "([^" .. q .. "]*)") or "")
    end
    return U.html_unescape(rest:match("^([^%s>]*)") or "")
end

-- Iterates <a ...>inner</a>: returns href, inner, tag
function U.anchors(body)
    local low = body:lower()
    local pos = 1
    return function()
        while true do
            local s = low:find("<a[%s]", pos)
            if not s then return nil end
            local te = body:find(">", s, true)
            if not te then return nil end
            local tag = body:sub(s, te)
            local cs, ce = low:find("</a>", te, true)
            local inner = cs and body:sub(te + 1, cs - 1) or ""
            pos = (ce or te) + 1
            local href = U.attr(tag, "href")
            return href, inner, tag
        end
    end
end

-- URLs ------------------------------------------------------------------------------------------
function U.split_url(u)
    local scheme, rest = u:match("^(%a[%w+.-]*)://(.*)$")
    if not scheme then return nil end
    local host, tail = rest:match("^([^/?#]*)(.*)$")
    local path, query = tail:match("^([^?#]*)%??([^#]*)")
    return { scheme = scheme:lower(), host = host, path = path ~= "" and path or "/", query = query or "" }
end

function U.origin(u)
    local p = U.split_url(u)
    return p and (p.scheme .. "://" .. p.host) or ""
end

function U.query_param(u, name)
    local p = U.split_url(u)
    if not p then return nil end
    for pair in p.query:gmatch("[^&]+") do
        local k, v = pair:match("^([^=]*)=?(.*)$")
        if U.percent_decode(k) == name then return U.percent_decode(v) end
    end
    return nil
end

local function normalise_path(path)
    local segs, out = {}, {}
    for seg in (path .. "/"):gmatch("([^/]*)/") do segs[#segs + 1] = seg end
    local trailing = path:sub(-1) == "/"
    for i, seg in ipairs(segs) do
        if seg == ".." then
            if #out > 1 then table.remove(out) end
        elseif seg ~= "." and not (seg == "" and i > 1 and i < #segs) then
            out[#out + 1] = seg
        end
    end
    local p = table.concat(out, "/")
    if p:sub(1, 1) ~= "/" then p = "/" .. p end
    if trailing and p:sub(-1) ~= "/" then p = p .. "/" end
    return p
end

function U.absolute(base, rel)
    if rel:match("^%a[%w+.-]*:") then return rel end
    local b = U.split_url(base)
    if not b then return rel end
    local head = b.scheme .. "://" .. b.host
    if rel:sub(1, 2) == "//" then return b.scheme .. ":" .. rel end
    if rel:sub(1, 1) == "/" then
        local p, q = rel:match("^([^?#]*)(.*)$")
        return head .. normalise_path(p) .. q
    end
    if rel:sub(1, 1) == "?" then return head .. b.path .. rel end
    if rel:sub(1, 1) == "#" then return head .. b.path .. (b.query ~= "" and ("?" .. b.query) or "") end
    local dir = b.path:match("^(.*/)") or "/"
    local p, q = (dir .. rel):match("^([^?#]*)(.*)$")
    return head .. normalise_path(p) .. q
end

function U.same_url(a, b)
    local pa, pb = U.split_url(U.escape_loose(a)), U.split_url(U.escape_loose(b))
    if not pa or not pb then return a == b end
    local function trim(p) return (p:gsub("/+$", "")) end
    return pa.host == pb.host and trim(pa.path) == trim(pb.path)
        and (U.query_param(a, "dir") or "") == (U.query_param(b, "dir") or "")
end

function U.ext_of(path)
    local name = path:match("[^/]*$") or ""
    local e = name:match("%.([%w]+)$")
    return e and e:lower() or ""
end

function U.sanitize(s)
    s = tostring(s or ""):gsub("[%c]", " "):gsub('[/\\:*?"<>|]', "_"):gsub("%s+", " ")
    s = s:gsub("^[%. ]+", ""):gsub("[%. ]+$", "")
    return s
end

function U.clamp(v, lo, hi)
    v = tonumber(v) or lo
    if v < lo then return lo end
    if v > hi then return hi end
    return v
end

function U.split_comma(s)
    local out = {}
    for part in tostring(s or ""):gmatch("[^,]+") do
        part = part:gsub("^%s+", ""):gsub("%s+$", "")
        if part ~= "" then out[#out + 1] = part end
    end
    return out
end

return U
