package main

// Finding a working Z-library server: the plugin's Discovery + Api.healthCheck + Api.fetchDynamicDomains.

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var domainSources = []string{
	"https://fastly.jsdelivr.net/gh/ZlibraryKO/zlibrary.koplugin@main/assets/domains.json",
	"https://cdn.jsdelivr.net/gh/ZlibraryKO/zlibrary.koplugin@main/assets/domains.json",
	"https://raw.githubusercontent.com/ZlibraryKO/zlibrary.koplugin/main/assets/domains.json",
}

func normMirror(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http") {
		s = "https://" + s
	}
	return strings.TrimRight(s, "/")
}

// healthCheck: GET <base>/eapi/info/ok, following one mirror move. Returns elapsed ms or -1.
func (a *App) healthCheck(ctx context.Context, base string) (string, int) {
	start := time.Now()
	for hop := 0; hop < 2; hop++ {
		r := a.rawDo(ctx, reqOpts{URL: base + "/eapi/info/ok", Block: 8 * time.Second, Total: 10 * time.Second,
			Headers: map[string]string{"Accept": "application/json"}})
		if r.Err != nil {
			return base, -1
		}
		if isRedirect(r.Status) {
			if nu := originOf(resolveURL(base+"/eapi/info/ok", r.Header.Get("Location"))); nu != "" && nu != base {
				base = nu
				continue
			}
			return base, -1
		}
		if r.Status != 200 {
			return base, -1
		}
		if d, ok := decodeJSON(r.Body); ok && isOne(d["success"]) {
			ms := int(time.Since(start) / time.Millisecond)
			if ms < 1 {
				ms = 1
			}
			return base, ms
		}
		return base, -1
	}
	return base, -1
}

func domainsFrom(d map[string]any) []string {
	var out []string
	for _, x := range asList(d["domains"]) {
		if m := asMap(x); m != nil {
			if s := normMirror(str(m["domain"])); s != "" {
				out = append(out, s)
			}
		} else if s := normMirror(str(x)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) fetchDomains(ctx context.Context) []string {
	srcs := append([]string{}, domainSources...)
	if b := a.baseURL(); b != "" {
		srcs = append(srcs, b+"/eapi/info/domains/singlelogin")
	}
	for _, u := range srcs {
		if ctx.Err() != nil {
			return nil
		}
		r := a.rawDo(ctx, reqOpts{URL: u, Block: 8 * time.Second, Total: 12 * time.Second})
		if r.Err != nil || r.Status != 200 {
			continue
		}
		if d, ok := decodeJSON(r.Body); ok {
			if l := domainsFrom(d); len(l) > 0 {
				return l
			}
		}
	}
	return nil
}

type mirror struct {
	URL string `json:"url"`
	MS  int    `json:"ms"`
}

func (a *App) discover(ctx context.Context, apply bool) R {
	a.setProg("Fetching the server list...")
	seen := map[string]bool{}
	var cands []string
	add := func(s string) {
		if s = normMirror(s); s != "" && !seen[s] {
			seen[s] = true
			cands = append(cands, s)
		}
	}
	add(a.baseURL())
	for _, s := range seedURLs {
		add(s)
	}
	var cached struct {
		Domains []string `json:"domains"`
	}
	if readJSON(a.path("var", "domains.json"), &cached) {
		for _, s := range cached.Domains {
			add(s)
		}
	}
	if fresh := a.fetchDomains(ctx); len(fresh) > 0 {
		for _, s := range fresh {
			add(s)
		}
		a.writeJSON(a.path("var", "domains.json"), map[string]any{"domains": fresh})
	}
	if ctx.Err() != nil {
		return fail(newErr("cancelled", "Cancelled."))
	}
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		results []mirror
		done    int
	)
	sem := make(chan struct{}, 6)
	for _, c := range cands {
		wg.Add(1)
		sem <- struct{}{}
		go func(c string) {
			defer wg.Done()
			defer func() { <-sem }()
			real, ms := a.healthCheck(ctx, c)
			mu.Lock()
			done++
			if ms > 0 {
				results = append(results, mirror{URL: real, MS: ms})
			}
			n := done
			mu.Unlock()
			a.setProg(fmt.Sprintf("Checked %d of %d servers", n, len(cands)))
		}(c)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return fail(newErr("cancelled", "Cancelled."))
	}
	// A mirror that moved shows up twice (old and new address): keep the fastest per address.
	best := map[string]int{}
	for _, m := range results {
		if v, ok := best[m.URL]; !ok || m.MS < v {
			best[m.URL] = m.MS
		}
	}
	var list []mirror
	for u, ms := range best {
		list = append(list, mirror{URL: u, MS: ms})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].MS < list[j].MS })
	a.writeJSON(filepath.Join(a.path("var"), "mirrors.json"), list)
	if len(list) == 0 {
		return R{"ok": false, "code": "net", "error": "No Z-library server answered. Check Wi-Fi and try again later.", "mirrors": list}
	}
	res := R{"ok": true, "mirrors": list, "checked": len(cands)}
	if apply {
		a.Handle("set_base", func(k string) string { return map[string]string{"url": list[0].URL}[k] })
		res["applied"] = list[0].URL
	}
	return res
}
