-- Indexing a folder source: read the site's folders level by level, keep every book and author name,
-- then search that list on the device. The crawler is a state machine (one page per step()), so the UI
-- can run it between taps. Pure Lua: fetch(url) is passed in.
local U = require("libsrc.util")
local Folder = require("libsrc.folder")

local Index = {}
Index.MAX_PAGES = 6000
Index.MAX_ENTRIES = 60000

-- Entry kinds: b = book folder (holds files), f = loose file, a = author folder, d = folder not opened.
local Crawler = {}
Crawler.__index = Crawler

function Index.new_crawler(src, fetch)
    return setmetatable({
        src = src, fetch = fetch, entries = {}, pages = 0, depth = 1, failed = 0, cache = {},
        level = { { url = src.url, path = {} } }, nxt = {}, cur = 1, visited = { [src.url] = true },
        done = false, max_depth = 6, err = nil,
    }, Crawler)
end

-- one folder page, read and parsed once (kept while a probe needs it), one retry
function Crawler:kids(url)
    local c = self.cache[url]
    if c then return c end
    local body, err
    for _ = 1, 2 do
        body, err = self.fetch(url)
        if body then break end
    end
    if not body then
        if err and tostring(err):find("browser check", 1, true) then self.err = err end
        return nil
    end
    c = Folder.parse(body, url, self.src.url)
    self.cache[url] = c
    return c
end

-- Look at the first folders of a list: if they hold book files (and no folders) the list is made of book
-- folders, whose names are the books; they need not be opened one by one.
function Crawler:children_are_books(folders)
    local saw_container = false
    for i = 1, math.min(2, #folders) do
        local kids = self:kids(folders[i].url)
        if kids then
            local has_file, has_dir = false, false
            for _, k in ipairs(kids) do
                if k.kind == "file" and not Folder.META_EXT[k.format] then has_file = true
                elseif k.kind == "folder" then has_dir = true end
            end
            if has_dir then saw_container = true end
            if has_file and not has_dir then return true end
        end
    end
    return not saw_container
end

function Crawler:step()
    if self.done then return true end
    local it = self.level[self.cur]
    if not it then
        self.depth = self.depth + 1
        self.level, self.nxt, self.cur = self.nxt, {}, 1
        if self.depth > self.max_depth or #self.level == 0 or self.pages >= Index.MAX_PAGES
            or #self.entries >= Index.MAX_ENTRIES then
            self.done = true
        end
        return self.done
    end
    self.cur = self.cur + 1
    local kids = self:kids(it.url)
    self.cache[it.url] = nil
    self.pages = self.pages + 1
    if not kids then self.failed = self.failed + 1; return false end
    local files, folders = {}, {}
    for _, k in ipairs(kids) do
        if k.kind ~= "file" then folders[#folders + 1] = k
        elseif not Folder.META_EXT[k.format] then files[#files + 1] = k end
    end
    local path_str = table.concat(it.path, " / ")
    if #files > 0 and #folders == 0 and #it.path > 0 then
        local fm, seen = {}, {}
        for _, f in ipairs(files) do
            if not seen[f.format] then seen[f.format] = true; fm[#fm + 1] = f.format end
        end
        local parent = #it.path > 1 and table.concat(it.path, " / ", 1, #it.path - 1) or ""
        self.entries[#self.entries + 1] = { t = it.path[#it.path], u = it.url, k = "b", f = table.concat(fm, ","), p = parent }
    else
        for _, f in ipairs(files) do
            self.entries[#self.entries + 1] = { t = f.title, u = f.url, k = "f", f = f.format, p = path_str }
        end
    end
    local leaf = #folders > 0 and self:children_are_books(folders)
    for _, d in ipairs(folders) do
        if not leaf and self.depth < self.max_depth then
            if not self.visited[d.url] then
                self.visited[d.url] = true
                local np = {}
                for i, v in ipairs(it.path) do np[i] = v end
                np[#np + 1] = d.title
                self.nxt[#self.nxt + 1] = { url = d.url, path = np }
            end
        else
            self.entries[#self.entries + 1] = { t = d.title, u = d.url, k = "d", p = path_str }
        end
    end
    return false
end

-- "A، B" -> { "A", "B" }
function Index.split_authors(s)
    local out = {}
    s = tostring(s or ""):gsub("،", ","):gsub(";", ",")
    for part in s:gmatch("[^,]+") do
        part = part:gsub("^%s+", ""):gsub("%s+$", "")
        if part ~= "" then out[#out + 1] = part end
    end
    return out
end

-- Drops old author entries, rebuilds them from the books' authors (with a count), sets the searchable text.
function Index.finalize(entries, src)
    local books, counts, order = {}, {}, {}
    for _, e in ipairs(entries) do
        if e.k ~= "a" then
            for _, n in ipairs(Index.split_authors(e.a)) do
                if not counts[n] then order[#order + 1] = n; counts[n] = 0 end
                counts[n] = counts[n] + 1
            end
            books[#books + 1] = e
        end
    end
    do
        table.sort(order)
        for _, n in ipairs(order) do books[#books + 1] = { t = n, k = "a", c = counts[n] } end
    end
    for _, e in ipairs(books) do e.n = U.norm((e.t or "") .. " " .. (e.a or "") .. " " .. (e.p or "")) end
    return books
end

-- Finished index table from the crawl.
function Crawler:finish()
    return { built = os.time(), pages = self.pages, partial = (self.pages >= Index.MAX_PAGES),
        entries = Index.finalize(self.entries, self.src) }
end

-- The author step: each book folder is opened for its formats and its .opf metadata file (the author).
-- One book per step(); skips books done before, so it can stop and continue.
local Authors = {}
Authors.__index = Authors

local function opf_authors(opf)
    local names, seen = {}, {}
    for inner in opf:gmatch("<[dD][cC]:[cC]reator[^>]*>(.-)</[dD][cC]:[cC]reator>") do
        inner = inner:gsub("<!%[CDATA%[(.-)%]%]>", "%1")
        local n = U.text_of(inner)
        if n ~= "" and not seen[n] then seen[n] = true; names[#names + 1] = n end
    end
    if #names == 0 then
        for inner in opf:gmatch("<[cC]reator[^>]*>(.-)</[cC]reator>") do
            inner = inner:gsub("<!%[CDATA%[(.-)%]%]>", "%1")
            local n = U.text_of(inner)
            if n ~= "" and not seen[n] then seen[n] = true; names[#names + 1] = n end
        end
    end
    return table.concat(names, "، ")
end
Index.opf_authors = opf_authors

function Index.new_authors(src, entries, fetch)
    local todo = {}
    for i, e in ipairs(entries) do
        if (e.k == "b" or e.k == "d") and not e.x then todo[#todo + 1] = i end
    end
    return setmetatable({ src = src, entries = entries, fetch = fetch, todo = todo, pos = 1, total = #todo, done = false, with_opf = 0, no_opf = false }, Authors)
end

function Authors:step()
    if self.done then return true end
    local i = self.todo[self.pos]
    if not i then self.done = true; return true end
    self.pos = self.pos + 1
    local e = self.entries[i]
    local body = self.fetch(e.u)
    if not body then return false end -- tried again next time
    local fm, seen, opf = {}, {}, nil
    for _, k in ipairs(Folder.parse(body, e.u, self.src.url)) do
        if k.kind == "file" then
            if Folder.META_EXT[k.format] then opf = opf or k.url
            elseif not seen[k.format] then seen[k.format] = true; fm[#fm + 1] = k.format end
        end
    end
    local author = ""
    if opf then
        local ob = self.fetch(opf)
        if ob then author = opf_authors(ob) end
    end
    if #fm > 0 then e.k = "b"; e.f = table.concat(fm, ",") end
    if author ~= "" then e.a = author end
    if opf then self.with_opf = self.with_opf + 1 end
    e.x = true
    if self.pos > 20 and self.with_opf == 0 then self.done, self.no_opf = true, true end -- twenty books, no author file: none here
    return false
end

function Authors:progress() return self.pos - 1, self.total end
function Authors:finish() return { built = os.time(), pages = 0, partial = not self.done, entries = Index.finalize(self.entries, self.src) } end

-- mode "authors" lists author entries; otherwise books. author filters by the author name.
function Index.search(idx, q, author, mode)
    local toks = {}
    for t in U.norm(q or ""):gmatch("%S+") do toks[#toks + 1] = t end
    local an = U.norm(author or "")
    local hits = {}
    for _, e in ipairs(idx.entries) do
        local ok = true
        if mode == "authors" then ok = e.k == "a" else ok = e.k ~= "a" end
        if ok and an ~= "" then
            local m = false
            for _, n in ipairs(Index.split_authors(e.a)) do if U.norm(n) == an then m = true; break end end
            ok = m
        end
        if ok then
            for _, t in ipairs(toks) do
                if not e.n:find(t, 1, true) then ok = false; break end
            end
        end
        if ok then
            local b = { id = e.u, title = e.t, author = e.a or "", format = e.f or "", url = e.u, count = e.c, indexed = true }
            if e.k == "f" then b.kind = "file"; b.format = (e.f or ""):match("^[^,]*") or ""
            elseif e.k == "a" then b.kind = "folder"; b.ctype = "author"; b.author = ""
            else b.kind = "folder" end
            hits[#hits + 1] = b
        end
    end
    table.sort(hits, function(x, y) return U.norm(x.title) < U.norm(y.title) end)
    return hits
end

-- Structure sampling and the built-in guess ------------------------------------------------------
function Index.sample(src, fetch, progress)
    local stats, samples = {}, {}
    local level = { { url = src.url, path = {} } }
    for depth = 1, 4 do
        if #level == 0 then break end
        local st = { level = depth, pages = 0, folders = 0, files = 0 }
        local nxt = {}
        for i = 1, math.min(6, #level) do
            local it = level[i]
            local body = fetch(it.url)
            if body then
                if progress then progress(depth) end
                st.pages = st.pages + 1
                local kids = Folder.parse(body, it.url, src.url)
                for _, k in ipairs(kids) do
                    if k.kind == "file" and k.format == "opf" then st.opf = (st.opf or 0) + 1 end
                    if k.kind == "file" then st.files = st.files + 1
                    else
                        st.folders = st.folders + 1
                        samples[depth] = samples[depth] or {}
                        if #samples[depth] < 25 then samples[depth][#samples[depth] + 1] = k.title end
                        if #nxt < 40 then nxt[#nxt + 1] = { url = k.url, path = {} } end
                    end
                end
            elseif depth == 1 then
                return nil, nil, "The start page could not be read."
            end
        end
        stats[#stats + 1] = st
        local step = (#nxt > 6) and math.floor(#nxt / 6) or 1
        level = {}
        for i = 1, #nxt, step do level[#level + 1] = nxt[i] end
    end
    return stats, samples
end

function Index.heuristic(stats)
    local sg = { max_depth = 2, author_level = 0, index_books = true, index_authors = false,
        notes = "Guessed from the shape of the folders." }
    local deepest = 0
    for _, st in ipairs(stats) do
        if st.files > 0 then deepest = st.level; break end
    end
    if deepest >= 3 then sg.max_depth = deepest - 1 end
    for k = 1, #stats do
        if stats[k].folders >= 30 and deepest >= k + 2 then
            sg.author_level, sg.index_authors = k, true
            sg.notes = string.format("Level %d looks like authors (many folders, each holding books).", k)
            break
        end
    end
    if sg.max_depth < sg.author_level + 1 then sg.max_depth = sg.author_level + 1 end
    sg.max_depth = U.clamp(sg.max_depth, 1, 5)
    for _, st in ipairs(stats) do
        if (st.opf or 0) > 0 then
            sg.index_opf, sg.index_authors = true, true
            sg.notes = sg.notes .. " Book folders have .opf metadata files, so authors can be read from them."
            break
        end
    end
    return sg
end

return Index
