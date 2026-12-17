-- Reading a "folders of books" page: links that lead to more folders, and links to book files.
local U = require("libsrc.util")

local Folder = {}

Folder.BOOK_EXT = { azw3 = true, azw = true, epub = true, mobi = true, pdf = true, txt = true, fb2 = true, djvu = true,
    djv = true, cbz = true, cbr = true, rtf = true, doc = true, docx = true, kfx = true, prc = true }

Folder.META_EXT = { opf = true }

local function host_key(origin) return (origin:gsub("://www%.", "://"):gsub("^https://", "http://")) end

-- Entries: { kind = "folder"|"file", title, url, format }.  A file is a link whose address or text ends
-- in a known extension; its address is kept literally ("./" and "//" included) because the site writes it so.
function Folder.parse(body, page_url, src_url)
    body = U.strip_scripts(body)
    local out, seen = {}, {}
    local base_origin = host_key(U.origin(page_url))
    local rp = U.split_url(U.escape_loose(src_url))
    local root_path = rp and rp.path or ""
    local src_dir = src_url:match("^(.*/)") or src_url
    if #src_dir <= #"https://" then src_dir = src_url .. "/" end
    for href, inner in U.anchors(body) do
        local lowh = href:lower()
        if href ~= "" and href:sub(1, 1) ~= "#" and not lowh:match("^javascript:") and not lowh:match("^mailto:") then
            local full = U.absolute(U.escape_loose(page_url), U.escape_loose(href))
            local label = U.text_of(inner)
            local pu = U.split_url(full)
            if pu then
                local path_ext = U.ext_of(pu.path)
                local text_ext = ""
                local te = label:match("%.(%w+)$")
                if te and #te <= 5 then text_ext = te:lower() end
                local known = function(e) return Folder.BOOK_EXT[e] or Folder.META_EXT[e] end
                local is_file = known(path_ext) or (not href:find("dir=", 1, true) and known(text_ext))
                if is_file then
                    local furl = full
                    if not (lowh:match("^http://") or lowh:match("^https://")) then
                        if href:sub(1, 1) == "/" then furl = U.escape_loose(U.origin(src_dir) .. href)
                        else furl = U.escape_loose(src_dir .. href) end
                    end
                    local ext = known(path_ext) and path_ext or text_ext
                    if not seen[furl] then
                        local name = label
                        if name == "" then name = pu.path:match("[^/]*$") or "" end
                        if name:lower():sub(-(#ext + 1)) == "." .. ext then name = name:sub(1, #name - #ext - 1) end
                        seen[furl] = true
                        out[#out + 1] = { kind = "file", title = name, url = furl, format = ext }
                    end
                elseif not seen[full] then
                    local is_dir = pu.query:find("dir=", 1, true) ~= nil or pu.path:sub(-1) == "/"
                    if is_dir and label ~= "" and label:lower() ~= "home" and label:lower() ~= "parent directory"
                        and label:sub(1, 2) ~= ".." then
                        local ok = host_key(U.origin(full)) == base_origin
                        if ok and root_path ~= "" and pu.path:sub(1, #root_path) ~= root_path then ok = false end
                        if ok and U.same_url(full, page_url) then ok = false end
                        if ok then
                            seen[full] = true
                            out[#out + 1] = { kind = "folder", title = label, url = full }
                        end
                    end
                end
            end
        end
    end
    return out
end

return Folder
