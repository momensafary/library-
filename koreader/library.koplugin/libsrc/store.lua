-- Saves the indexes (one JSON file per source) next to KOReader's data.
local DataStorage = require("datastorage")
local json = require("json")
local U = require("libsrc.util")

local Store = {}
local cache = {}

function Store.dir()
    local d = DataStorage:getDataDir() .. "/library_data"
    local lfs = require("libs/libkoreader-lfs")
    if lfs.attributes(d, "mode") ~= "directory" then lfs.mkdir(d) end
    return d
end

local function path(id) return Store.dir() .. "/index_" .. U.sanitize(id) .. ".json" end

function Store.save(id, idx)
    local tmp = path(id) .. ".tmp"
    local f = io.open(tmp, "wb")
    if not f then return false end
    f:write(json.encode(idx))
    f:close()
    os.remove(path(id))
    os.rename(tmp, path(id))
    cache[id] = idx
    return true
end

function Store.load(id)
    if cache[id] then return cache[id] end
    local f = io.open(path(id), "rb")
    if not f then return nil end
    local text = f:read("*a")
    f:close()
    local ok, d = pcall(json.decode, text)
    if ok and type(d) == "table" and type(d.entries) == "table" then
        cache[id] = d
        return d
    end
    return nil
end

function Store.delete(id)
    cache[id] = nil
    os.remove(path(id))
end

function Store.read_file(name)
    local f = io.open(Store.dir() .. "/" .. name, "r")
    if not f then return nil end
    local t = f:read("*a")
    f:close()
    return t
end

return Store
