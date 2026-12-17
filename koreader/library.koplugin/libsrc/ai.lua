-- The optional AI helper: one small question per source. Providers with a free tier first.
local AI = {}

AI.providers = {
    { id = "gemini", name = "Google Gemini", free = true, style = "gemini",
      url = "https://generativelanguage.googleapis.com/v1beta/models/%MODEL%:generateContent",
      models = { "gemini-2.0-flash", "gemini-2.5-flash", "gemini-1.5-flash" }, where = "aistudio.google.com (Get API key)" },
    { id = "groq", name = "Groq", free = true, style = "openai", url = "https://api.groq.com/openai/v1/chat/completions",
      models = { "llama-3.3-70b-versatile", "llama-3.1-8b-instant" }, where = "console.groq.com (API keys)" },
    { id = "openrouter", name = "OpenRouter (free models)", free = true, style = "openai",
      url = "https://openrouter.ai/api/v1/chat/completions",
      models = { "meta-llama/llama-3.3-70b-instruct:free", "google/gemini-2.0-flash-exp:free", "deepseek/deepseek-chat-v3-0324:free" },
      where = "openrouter.ai (Keys); use models ending in :free" },
    { id = "mistral", name = "Mistral", free = true, style = "openai", url = "https://api.mistral.ai/v1/chat/completions",
      models = { "mistral-small-latest", "open-mistral-nemo" }, where = "console.mistral.ai (API keys)" },
    { id = "cerebras", name = "Cerebras", free = true, style = "openai", url = "https://api.cerebras.ai/v1/chat/completions",
      models = { "llama3.1-8b", "llama-3.3-70b" }, where = "cloud.cerebras.ai (API keys)" },
    { id = "anthropic", name = "Anthropic Claude (paid)", free = false, style = "anthropic",
      url = "https://api.anthropic.com/v1/messages", models = { "claude-sonnet-5-5", "claude-haiku-5-5" },
      where = "console.anthropic.com (API keys)" },
}

function AI.provider(id)
    for _, p in ipairs(AI.providers) do if p.id == id then return p end end
    return AI.providers[1]
end

AI.PROMPT_HEAD = [[You help a small e-reader app index a website that lists book folders and files as links.
Given the statistics and sample folder names below, answer with ONLY a JSON object, no other text:
{"author_level": <0-4>, "max_depth": <1-5>, "index_books": true, "index_authors": <true|false>, "notes": "<one short sentence>"}
- max_depth: how many folder levels must be read to reach the books (book folders hold the files).
- author_level: the folder level (1 = first level under the start page) whose folder names are AUTHORS, or 0 if the site has no author level.
- Collection/category folders (a handful of big folders) are not authors.
]]

function AI.prompt(src, stats, samples)
    local t = { AI.PROMPT_HEAD, "\nSite: ", src.name or "", " (", src.url or "", ")\n",
        "Level statistics (pages looked at, folders, files):\n" }
    for _, s in ipairs(stats) do
        t[#t + 1] = string.format("level %d: pages=%d folders=%d files=%d\n", s.level, s.pages, s.folders, s.files)
    end
    for lv = 1, 4 do
        if samples[lv] and #samples[lv] > 0 then
            t[#t + 1] = string.format("sample folder names at level %d: %s\n", lv, table.concat(samples[lv], " | "))
        end
    end
    return table.concat(t)
end

-- Returns url, headers, body (json_encode is passed in: KOReader's json module).
function AI.request(p, model, key, prompt, json_encode)
    local url = p.url:gsub("%%MODEL%%", (model:gsub("[^%w%-_%.]", function(c) return string.format("%%%02X", c:byte()) end)))
    local headers = { ["Content-Type"] = "application/json" }
    local body
    if p.style == "gemini" then
        body = json_encode({ contents = { { parts = { { text = prompt } } } },
            generationConfig = { maxOutputTokens = 500, temperature = 0.1 } })
        headers["x-goog-api-key"] = key
    elseif p.style == "anthropic" then
        body = json_encode({ model = model, max_tokens = 500, messages = { { role = "user", content = prompt } } })
        headers["x-api-key"] = key
        headers["anthropic-version"] = "2023-06-01"
    else
        body = json_encode({ model = model, max_tokens = 500, temperature = 0.1,
            messages = { { role = "user", content = prompt } } })
        headers["Authorization"] = "Bearer " .. key
        if p.id == "openrouter" then
            headers["HTTP-Referer"] = "https://github.com/library-kual"
            headers["X-Title"] = "Library for KOReader"
        end
    end
    headers["Content-Length"] = tostring(#body)
    return url, headers, body
end

-- The model's text out of the decoded answer, or nil, message.
function AI.extract(p, d)
    if type(d) ~= "table" then return nil, "unreadable answer" end
    local text = ""
    if p.style == "gemini" then
        local c = d.candidates and d.candidates[1]
        for _, part in ipairs(c and c.content and c.content.parts or {}) do text = text .. (part.text or "") end
    elseif p.style == "anthropic" then
        for _, part in ipairs(d.content or {}) do if part.type == "text" then text = text .. (part.text or "") end end
    else
        local c = d.choices and d.choices[1]
        text = c and c.message and c.message.content or ""
    end
    if text == "" then
        local e = d.error
        local msg = type(e) == "table" and e.message or (type(e) == "string" and e) or d.message
        return nil, msg or "no text in the answer"
    end
    return text
end

-- The JSON object out of the model's text.
function AI.parse_suggestion(text, json_decode)
    local a, b = text:find("{", 1, true), nil
    for i = #text, 1, -1 do if text:sub(i, i) == "}" then b = i; break end end
    if not a or not b or b < a then return nil, "The AI answer had no suggestion in it." end
    local ok, d = pcall(json_decode, text:sub(a, b))
    if not ok or type(d) ~= "table" then return nil, "The AI answer could not be read." end
    local function clamp(v, lo, hi) v = tonumber(v) or lo; return math.max(lo, math.min(hi, math.floor(v))) end
    local sg = { author_level = clamp(d.author_level, 0, 4), max_depth = clamp(d.max_depth, 1, 5), index_books = true,
        notes = type(d.notes) == "string" and d.notes or "" }
    sg.index_authors = sg.author_level > 0
    if sg.max_depth < sg.author_level + 1 then sg.max_depth = sg.author_level + 1 end
    return sg
end

return AI
