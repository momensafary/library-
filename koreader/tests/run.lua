-- Run from koreader/library.koplugin:   texlua ../tests/run.lua    (or any Lua 5.1+ / LuaJIT)
package.path = "./?.lua;" .. package.path
local U = require("libsrc.util")
local Folder = require("libsrc.folder")
local Index = require("libsrc.index")
local Anna = require("libsrc.anna")
local AI = require("libsrc.ai")

local failures = 0
local function check(name, cond, extra)
    print((cond and "ok   " or "FAIL ") .. name .. (extra and (" - " .. tostring(extra)) or ""))
    if not cond then failures = failures + 1 end
end

-- syntax of every module of the plugin (loadfile only compiles)
for _, f in ipairs({ "main.lua", "libsrc/util.lua", "libsrc/folder.lua", "libsrc/index.lua", "libsrc/anna.lua", "libsrc/ai.lua",
    "libsrc/net.lua", "libsrc/store.lua", "libsrc/ui.lua", "libsrc/library.lua" }) do
    local fh = io.open(f)
    if fh then fh:close(); local ok, err = loadfile(f); check("compiles " .. f, ok ~= nil, err) end
end

-- util
check("norm hamza/ya/ta", U.norm("أباطيل وأسمار") == U.norm("اباطيل واسمار"))
check("norm digits", U.norm("٤٠ أربعون") == "40 اربعون", U.norm("٤٠ أربعون"))
check("norm marks", U.norm("تَفْسِيرُ") == U.norm("تفسير"))
check("absolute rel", U.absolute("http://h/kindle/", "?dir=x") == "http://h/kindle/?dir=x")
check("absolute path", U.absolute("http://h/a/b/c.html", "../d/e") == "http://h/a/d/e", U.absolute("http://h/a/b/c.html", "../d/e"))
check("escape_loose", U.escape_loose("a b/ب") == "a%20b/%D8%A8")
check("query_param", U.query_param("http://h/?dir=.//a%20b&x=1", "dir") == ".//a b")

-- synthetic copy of islamport.com/kindle (same shape as the real site)
local ROOT = "http://www.islamport.com/kindle/"
local SITE = {}
local function D(p) return ROOT .. "?dir=.//" .. p end
local function page(dirs, files)
    local rows = {}
    for _, d in ipairs(dirs or {}) do rows[#rows + 1] = string.format('<tr><td><a href="%s">%s</a></td></tr>', d[2], d[1]) end
    for _, f in ipairs(files or {}) do rows[#rows + 1] = string.format('<tr><td><a href="%s">%s</a></td></tr>', f[2], f[1]) end
    return '<html><body><ul><li><a href="' .. ROOT .. '?dir=./">HOME</a></li></ul><table>' .. table.concat(rows) ..
        '</table><a href="http://www.islamport.com/?dir=Book&order=name&sort=asc">File</a></body></html>'
end
local cols = { "المكتبة الشاملة للكندل", "المكتبة الميسرة المنتقاة للكندل", "مكتبة الكندل العربية" }
local function key(u) local p = U.split_url(U.escape_loose(u)); return p.path .. "|" .. (U.query_param(u, "dir") or "") end
local function put(u, body) SITE[key(u)] = body end
local ds = {}
for _, c in ipairs(cols) do ds[#ds + 1] = { c, D(c) } end
put(ROOT, page(ds))
local cats = { "كتب ابن تيمية", "كتب ابن القيم", "التفاسير", "العقيدة" }
for i = 1, 40 do cats[#cats + 1] = "موضوع " .. i end
local cd = {}
for _, c in ipairs(cats) do cd[#cd + 1] = { c, D(cols[1] .. "/" .. c) } end
put(D(cols[1]), page(cd))
local books = { ["كتب ابن تيمية"] = { "مجموع الفتاوى", "الاستقامة" }, ["كتب ابن القيم"] = { "زاد المعاد", "مدارج السالكين" },
    ["التفاسير"] = { "تفسير ابن كثير", "تفسير الطبري" } }
for _, c in ipairs(cats) do
    local bl = books[c] or { "كتاب " .. c .. " 1", "كتاب " .. c .. " 2" }
    local bd = {}
    for _, b in ipairs(bl) do
        bd[#bd + 1] = { b, D(cols[1] .. "/" .. c .. "/" .. b) }
        local base = ROOT .. ".//" .. cols[1] .. "/" .. c .. "/" .. b .. "/" .. b
        put(D(cols[1] .. "/" .. c .. "/" .. b), page(nil, { { b .. ".azw3", base .. ".azw3" }, { b .. ".epub", base .. ".epub" } }))
    end
    put(D(cols[1] .. "/" .. c), page(bd))
end
local md = {}
for i = 1, 5 do md[#md + 1] = { "ملخصات " .. i, D(cols[2] .. "/ملخصات " .. i) }; put(D(cols[2] .. "/ملخصات " .. i), page(nil, { { "x.pdf", ROOT .. "x.pdf" } })) end
put(D(cols[2]), page(md))
local big = { "أباطيل وأسمار", "أربعون حديثا", "يوتوبيا" }
for i = 1, 1500 do big[#big + 1] = "كتاب عربي " .. i end
local bigd = {}
for _, b in ipairs(big) do bigd[#bigd + 1] = { b, D(cols[3] .. "/" .. b) } end
put(D(cols[3]), page(bigd))
local fetched = 0
local function fetch(u) fetched = fetched + 1; return SITE[key(u)] end

local src = { id = "s1", name = "Arabic Kindle Books", url = ROOT, index_books = true, index_authors = true }
local stats = Index.sample(src, fetch)
local sg = Index.heuristic(stats)
check("heuristic finds author level 2 and depth 3", sg.author_level == 2 and sg.max_depth == 3, sg.author_level .. "/" .. sg.max_depth)
src.index_depth, src.author_level, src.index_authors = sg.max_depth, sg.author_level, sg.index_authors
fetched = 0
local c = Index.new_crawler(src, fetch)
while not c:step() do end
local idx = c:finish()
check("crawl is cheap", fetched < 150, fetched .. " pages")
check("index has entries", #idx.entries > 1500, #idx.entries)
local function names(hits) local o = {} for i = 1, math.min(#hits, 4) do o[#o + 1] = hits[i].title end return table.concat(o, ", ") end
local h = Index.search(idx, "يوتوبيا")
check("find book by name", #h == 1 and h[1].title == "يوتوبيا", names(h))
h = Index.search(idx, "اباطيل")
check("find book with hamza spelling", #h >= 1 and h[1].title == "أباطيل وأسمار", names(h))
h = Index.search(idx, "تفسير ابن كثير")
check("find book in a subject folder", #h == 1, names(h))
h = Index.search(idx, "ابن تيمية")
check("find by author/subject name", #h >= 2, #h .. " " .. names(h))
local f = Index.search(idx, "زاد المعاد")
check("folder book keeps nothing but opens as a folder", f[1] and f[1].kind == "folder")
-- plain folder parse
local kids = Folder.parse(SITE[key(D(cols[1] .. "/كتب ابن القيم/زاد المعاد"))], D("x"), ROOT)
check("files parsed with formats", #kids == 2 and kids[1].kind == "file" and kids[1].format == "azw3", kids[1] and kids[1].format)

-- Anna
local list_html = [[
<div class="result"><a href="/books/177697-atomic-habits"><img src="https://x/c.jpg" alt="Atomic Habits"></a>
<h3><a href="/books/177697-atomic-habits">Atomic Habits</a></h3>
<div>James Clear · 2018 · PDF · 5.9 MB · Books catalog</div><div>Publisher: Random House</div>
<p>An easy and proven way to build good habits and break bad ones, with practical strategies that work.</p></div>
<div class="result"><h3><a href="/books/42-deep-work">Deep Work</a></h3><div>Cal Newport · 2016 · EPUB · 1.4 MB · Books catalog</div></div>]]
local r = Anna.parse_list(list_html)
check("anna list: two results", #r == 2, #r)
check("anna list: fields", r[1] and r[1].title == "Atomic Habits" and r[1].author == "James Clear" and r[1].format == "pdf" and r[1].year == "2018" and r[1].size == "5.9 MB",
    r[1] and (r[1].title .. "|" .. r[1].author .. "|" .. r[1].format))
check("anna list: slug id", r[2] and r[2].id == "42-deep-work")
local account = [[<form action="/account/" method="post"><input type="hidden" name="csrf" value="abc">
<input type="password" name="key" placeholder="Secret key"><button type="submit">Log in with secret key</button></form>
<form action="/account/login" method="post"><input type="email" name="email"><input type="password" name="password"></form>]]
local forms = Anna.parse_forms(account)
check("anna forms parsed", #forms == 2 and #forms[1].inputs >= 2)
local f1, k1 = Anna.pick_login_form(forms, "key")
check("anna key form picked", f1 and k1 and k1.name == "key" and f1.action == "/account/")
local f2, e2, p2 = Anna.pick_login_form(forms, "email")
check("anna mail form picked", f2 and e2.name == "email" and p2.name == "password")
local jar = Anna.parse_cookie_string("a=1; b=2")
Anna.merge_set_cookie(jar, "aa_id=xyz; Path=/; Expires=Wed, 01 Jan 2031 00:00:00 GMT; HttpOnly, sess=q1; Path=/; Secure, old=; Max-Age=0")
check("cookie merge", jar.aa_id == "xyz" and jar.sess == "q1" and jar.a == "1" and jar.old == nil, Anna.join_cookies(jar))
local cands = Anna.download_candidates('<a href="/account">Log in</a><a href="/slow_download/abc/0/0">Slow download</a><a href="/fast_download/abc/0/0">Fast download</a><a href="http://x/f.epub">file</a>', "https://annas-archive.is/books/1")
check("download candidates ranked (fast first, login skipped)", #cands == 3 and cands[1].url:find("fast_download", 1, true) and cands[3].url:find("slow_download", 1, true) and not cands[1].url:find("account"), cands[1] and cands[1].url)
check("challenge detected", Anna.is_challenge("<html><title>Just a moment...</title>") and not Anna.is_challenge('{"a":1}'))
check("signed-out detected", Anna.looks_signed_out(account))
check("search url", Anna.search_url("https://a", "x y", 2, "EPUB", "titleA") == "https://a/search?q=x%20y&page=2&ext=epub&sort=title")

-- AI request shapes (JSON encoder stub)
local function enc(t) return "ENC" end
for _, id in ipairs({ "gemini", "groq", "openrouter", "mistral", "cerebras", "anthropic" }) do
    local p = AI.provider(id)
    local url, hd, body = AI.request(p, p.models[1], "KEY", "hi", enc)
    check("ai request " .. id, url:find("https://", 1, true) == 1 and body == "ENC" and (hd["Authorization"] or hd["x-api-key"] or hd["x-goog-api-key"]) ~= nil, url)
end
check("ai gemini model in url", AI.request(AI.provider("gemini"), "gemini-2.0-flash", "K", "p", enc):find("gemini%-2%.0%-flash") ~= nil)
check("ai extract openai", AI.extract(AI.provider("groq"), { choices = { { message = { content = "OK" } } } }) == "OK")
check("ai extract gemini", AI.extract(AI.provider("gemini"), { candidates = { { content = { parts = { { text = "OK" } } } } } }) == "OK")
check("ai extract anthropic", AI.extract(AI.provider("anthropic"), { content = { { type = "text", text = "OK" } } }) == "OK")
local sgv = AI.parse_suggestion('Sure! {"author_level": 2, "max_depth": 3, "notes": "x"} done', function(s) return { author_level = 2, max_depth = 3, notes = "x" } end)
check("ai suggestion parsed", sgv and sgv.author_level == 2 and sgv.max_depth == 3 and sgv.index_authors == true)


-- islamport-style indexing: names from the library listing, authors from each book's .opf (the way the Arabic Library plugin does it)
do
    local LIB = "مكتبة الكندل العربية"
    local SITE2, OPF = {}, {}
    local function k2(u) local p = U.split_url(U.escape_loose(u)); return (p.path:gsub("//+", "/")) .. "|" .. (U.query_param(u, "dir") or "") end
    local function page2(dirs, files)
        local rows = {}
        for _, d in ipairs(dirs or {}) do rows[#rows + 1] = '<a href="' .. d[2] .. '">' .. d[1] .. '</a>' end
        for _, f in ipairs(files or {}) do rows[#rows + 1] = '<a href="' .. f[2] .. '">' .. f[1] .. '</a>' end
        return '<html><a href="' .. ROOT .. '?dir=./">HOME</a>' .. table.concat(rows) .. '<a href="http://www.islamport.com/?dir=Book&order=name&sort=asc">File</a></html>'
    end
    SITE2[k2(ROOT)] = page2({ { LIB, D(LIB) } })
    local BK = { { "أباطيل وأسمار", "محمود محمد شاكر" }, { "أربعون حديثا", "أحمد الشقيري" }, { "زاد المعاد", "ابن القيم" },
        { "مدارج السالكين", "ابن القيم" }, { "تفسير ابن كثير", "ابن كثير" } }
    for i = 1, 100 do BK[#BK + 1] = { "كتاب " .. i, "مؤلف " .. (i % 10) } end
    local dl = {}
    for _, b in ipairs(BK) do
        dl[#dl + 1] = { b[1], D(LIB .. "/" .. b[1]) }
        local base = ".//" .. LIB .. "/" .. b[1] .. "/"
        SITE2[k2(D(LIB .. "/" .. b[1]))] = page2(nil, { { b[1] .. ".azw3", base .. b[1] .. ".azw3" }, { b[1] .. ".epub", base .. b[1] .. ".epub" },
            { b[1] .. ".jpg", base .. b[1] .. ".jpg" }, { b[1] .. ".opf", base .. b[1] .. ".opf" } })
        OPF[k2(ROOT .. base .. b[1] .. ".opf")] = '<package><metadata><dc:creator opf:role="aut">' .. b[2] .. '</dc:creator></metadata></package>'
    end
    SITE2[k2(D(LIB))] = page2(dl)
    local reqs = 0
    local function fetch2(u) reqs = reqs + 1; return OPF[k2(u)] or SITE2[k2(u)] end
    local s2 = { id = "i", name = "x", url = ROOT, index_books = true, index_opf = true, index_authors = true, index_depth = 2, author_level = 0 }
    local c2 = Index.new_crawler(s2, fetch2)
    while not c2:step() do end
    local names_only = c2.entries
    check("names step reads only the listings (plus one probe)", reqs <= 3, reqs .. " requests")
    local au2 = Index.new_authors(s2, names_only, fetch2)
    while not au2:step() do end
    local idx2 = au2:finish()
    local function find(q, a) return Index.search(idx2, q, a) end
    local r1 = find("اربعون")
    check("islamport: find by book name", #r1 == 1 and r1[1].author == "أحمد الشقيري" and r1[1].format == "azw3,epub", r1[1] and (r1[1].author .. "|" .. r1[1].format))
    local r2 = find("ابن القيم")
    check("islamport: find by author name", #r2 == 2, #r2)
    local r3 = find("", "ابن كثير")
    check("islamport: author filter", #r3 == 1 and r3[1].title == "تفسير ابن كثير")
    local au = Index.search(idx2, "", "", "authors")
    check("islamport: authors list", #au == 14, #au)
    check("file links keep ./ and // as the site writes them",
        Folder.parse(SITE2[k2(D(LIB .. "/زاد المعاد"))], D(LIB .. "/زاد المعاد"), ROOT)[1].url:find("/kindle/.//", 1, true) ~= nil,
        Folder.parse(SITE2[k2(D(LIB .. "/زاد المعاد"))], D(LIB .. "/زاد المعاد"), ROOT)[1].url)
    -- resume: a stopped author step continues where it stopped
    local part = Index.new_authors(s2, Index.new_crawler(s2, fetch2).entries, fetch2)
end

print(failures == 0 and "ALL OK" or (failures .. " FAILED"))
os.exit(failures == 0 and 0 or 1)
