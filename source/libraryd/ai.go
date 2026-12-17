package main

// The optional AI helper: one small question per source ("how is this site laid out?"). Several providers,
// most with a free tier, all driven by the reader's own key. Nothing is sent unless a key is saved.

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"time"
)

type aiProv struct {
	ID, Name, URL, Style string // Style: openai | gemini | anthropic
	Free                 bool
	Models               []string
}

var aiProviders = []aiProv{
	{"gemini", "Google Gemini", "https://generativelanguage.googleapis.com/v1beta/models/%MODEL%:generateContent", "gemini", true,
		[]string{"gemini-2.0-flash", "gemini-2.5-flash", "gemini-1.5-flash"}},
	{"groq", "Groq", "https://api.groq.com/openai/v1/chat/completions", "openai", true,
		[]string{"llama-3.3-70b-versatile", "llama-3.1-8b-instant"}},
	{"openrouter", "OpenRouter (free models)", "https://openrouter.ai/api/v1/chat/completions", "openai", true,
		[]string{"meta-llama/llama-3.3-70b-instruct:free", "google/gemini-2.0-flash-exp:free", "deepseek/deepseek-chat-v3-0324:free"}},
	{"mistral", "Mistral", "https://api.mistral.ai/v1/chat/completions", "openai", true,
		[]string{"mistral-small-latest", "open-mistral-nemo"}},
	{"cerebras", "Cerebras", "https://api.cerebras.ai/v1/chat/completions", "openai", true,
		[]string{"llama3.1-8b", "llama-3.3-70b"}},
	{"anthropic", "Anthropic Claude (paid)", "https://api.anthropic.com/v1/messages", "anthropic", false,
		[]string{"claude-sonnet-5-5", "claude-haiku-5-5"}},
}

func aiProvByID(id string) (aiProv, bool) {
	for _, p := range aiProviders {
		if p.ID == id {
			return p, true
		}
	}
	return aiProv{}, false
}

// aiCreds returns the chosen provider, its model and key. An old single "ai_key" counts as the Anthropic key.
func (a *App) aiCreds() (aiProv, string, string) {
	eff := a.effective()
	id := eff.AIProvider
	if id == "" {
		id = "gemini"
		if eff.AIKey != "" && len(eff.AIKeys) == 0 {
			id = "anthropic"
		}
	}
	p, ok := aiProvByID(id)
	if !ok {
		p = aiProviders[0]
	}
	key := eff.AIKeys[p.ID]
	if key == "" && p.ID == "anthropic" {
		key = eff.AIKey
	}
	model := eff.AIModels[p.ID]
	if model == "" && p.ID == "anthropic" {
		model = eff.AIModel
	}
	if model == "" {
		model = p.Models[0]
	}
	return p, model, key
}

// aiComplete sends one prompt and returns the model's text.
func (a *App) aiComplete(ctx context.Context, prompt string) (string, *apiErr) {
	p, model, key := a.aiCreds()
	if key == "" {
		return "", newErr("noai", "No API key saved for "+p.Name+".")
	}
	var body []byte
	target := strings.Replace(p.URL, "%MODEL%", url.PathEscape(model), 1)
	hdr := map[string]string{"content-type": "application/json"}
	switch p.Style {
	case "gemini":
		body, _ = json.Marshal(map[string]any{
			"contents":         []any{map[string]any{"parts": []any{map[string]string{"text": prompt}}}},
			"generationConfig": map[string]any{"maxOutputTokens": 500, "temperature": 0.1},
		})
		hdr["x-goog-api-key"] = key
	case "anthropic":
		body, _ = json.Marshal(map[string]any{"model": model, "max_tokens": 500,
			"messages": []map[string]string{{"role": "user", "content": prompt}}})
		hdr["x-api-key"] = key
		hdr["anthropic-version"] = "2023-06-01"
	default:
		body, _ = json.Marshal(map[string]any{"model": model, "max_tokens": 500, "temperature": 0.1,
			"messages": []map[string]string{{"role": "user", "content": prompt}}})
		hdr["Authorization"] = "Bearer " + key
		if p.ID == "openrouter" {
			hdr["HTTP-Referer"] = "https://github.com/library-kual"
			hdr["X-Title"] = "Library for Kindle"
		}
	}
	r := a.rawDo(ctx, reqOpts{Method: "POST", URL: target, Body: string(body), Headers: hdr, Block: 20 * time.Second, Total: 70 * time.Second})
	if r.Err != nil {
		return "", r.Err
	}
	m, ok := decodeJSON(r.Body)
	if !ok {
		return "", newErr("api", p.Name+" sent an answer that could not be read (HTTP "+itoa(r.Status)+").")
	}
	text := ""
	switch p.Style {
	case "gemini":
		for _, c := range asList(m["candidates"]) {
			if cm := asMap(c); cm != nil {
				if ct := asMap(cm["content"]); ct != nil {
					for _, part := range asList(ct["parts"]) {
						if pm := asMap(part); pm != nil {
							text += str(pm["text"])
						}
					}
				}
			}
			break
		}
	case "anthropic":
		for _, c := range asList(m["content"]) {
			if cm := asMap(c); cm != nil && str(cm["type"]) == "text" {
				text += str(cm["text"])
			}
		}
	default:
		for _, c := range asList(m["choices"]) {
			if cm := asMap(c); cm != nil {
				if msg := asMap(cm["message"]); msg != nil {
					text += str(msg["content"])
				}
			}
			break
		}
	}
	if text == "" {
		if msg := errMessage(m); msg != "" {
			return "", newErr("api", p.Name+": "+msg)
		}
		return "", newErr("api", p.Name+" answered with no text (HTTP "+itoa(r.Status)+").")
	}
	return text, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// aiKeyFromFile reads var/ai_key.txt (or var/ai_key_<provider>.txt): "provider=groq", "model=...", and the key itself on
// any other line.
func (a *App) aiKeyFromFile(provider string) R {
	paths := []string{a.path("var", "ai_key.txt")}
	if provider != "" {
		paths = append([]string{a.path("var", "ai_key_"+provider+".txt")}, paths...)
	}
	var b []byte
	var err error
	for _, p := range paths {
		if b, err = os.ReadFile(p); err == nil {
			break
		}
	}
	if err != nil {
		return fail(newErr("api", "No file found. Put the key in /mnt/us/library/var/ai_key.txt (first line the key; optional lines provider=gemini and model=...)."))
	}
	prov, model, key := provider, "", ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		low := strings.ToLower(line)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case strings.HasPrefix(low, "provider="):
			prov = strings.TrimSpace(line[len("provider="):])
		case strings.HasPrefix(low, "model="):
			model = strings.TrimSpace(line[len("model="):])
		case key == "":
			key = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "key="), "KEY="))
		}
	}
	if key == "" {
		return fail(newErr("api", "The file has no key in it."))
	}
	if prov == "" {
		prov = "gemini"
	}
	if _, ok := aiProvByID(prov); !ok {
		return fail(newErr("api", "Unknown provider \""+prov+"\" in the file."))
	}
	a.mu.Lock()
	if a.set.AIKeys == nil {
		a.set.AIKeys = map[string]string{}
	}
	if a.set.AIModels == nil {
		a.set.AIModels = map[string]string{}
	}
	a.set.AIKeys[prov] = key
	if model != "" {
		a.set.AIModels[prov] = model
	}
	a.set.AIProvider = prov
	a.mu.Unlock()
	a.saveSettings()
	return R{"ok": true, "provider": prov, "model": model}
}
