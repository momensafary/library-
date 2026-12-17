package main

// Anna's Archive: account sign-in (secret key or e-mail), browser cookies, server list, and the
// download chain. The site is read like a browser would, with HTML forms found on the page itself,
// because the layout of the mirrors differs and can change.

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const msgAnnaCheck = "Anna's Archive is showing a browser check. Open Settings > Anna's Archive > Browser cookies and paste the cookies from your computer's browser (see the steps there), or try another server."

var annaSeeds = []string{"https://annas-archive.is", "https://annas-archive.gl", "https://annas-archive.li", "https://annas-archive.se",
	"https://annas-archive.in", "https://annas-archive.pm", "https://annas-archive.org", "https://annas-archive.pk",
	"https://annas-archive.gd", "https://annas-archive.vg"}

func (a *App) annaHeaders() map[string]string {
	eff := a.effective()
	h := map[string]string{}
	if eff.AnnaCookie != "" {
		h["Cookie"] = eff.AnnaCookie
	}
	if eff.AnnaUA != "" {
		h["User-Agent"] = eff.AnnaUA
	}
	return h
}

// saveDebug keeps the last page that could not be read, so a layout change can be looked at later.
func (a *App) saveDebug(name, body string) {
	if len(body) > 300000 {
		body = body[:300000]
	}
	os.WriteFile(filepath.Join(a.path("var"), "last_"+name), []byte(body), 0o644)
}

// ------------------------------------------------------------------ cookies

func parseCookieString(s string) map[string]string {
	out := map[string]string{}
	for _, p := range strings.Split(s, ";") {
		p = strings.TrimSpace(p)
		if i := strings.Index(p, "="); i > 0 {
			out[p[:i]] = p[i+1:]
		}
	}
	return out
}

func joinCookies(m map[string]string) string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+m[k])
	}
	return strings.Join(parts, "; ")
}

// mergeSetCookie adds the cookies a response sets (name=value only) to jar; an empty value or an
// expired cookie removes it.
func mergeSetCookie(jar map[string]string, h http.Header) {
	for _, sc := range h.Values("Set-Cookie") {
		first := strings.SplitN(sc, ";", 2)[0]
		i := strings.Index(first, "=")
		if i <= 0 {
			continue
		}
		name, val := strings.TrimSpace(first[:i]), strings.TrimSpace(first[i+1:])
		lower := strings.ToLower(sc)
		if val == "" || strings.Contains(lower, "max-age=0") || strings.Contains(lower, "expires=thu, 01 jan 1970") {
			delete(jar, name)
		} else {
			jar[name] = val
		}
	}
}

// ------------------------------------------------------------------ forms

type formInput struct{ Name, Type, Value, Hint string }
type htmlForm struct {
	Action, Method string
	Inputs         []formInput
}

var (
	reFormTag  = regexp.MustCompile(`(?is)<form\b([^>]*)>(.*?)</form>`)
	reInputTag = regexp.MustCompile(`(?is)<(input|button)\b([^>]*)>`)
	reAttr     = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
)

func attrsOf(tag string) map[string]string {
	m := map[string]string{}
	for _, x := range reAttr.FindAllStringSubmatch(tag, -1) {
		v := x[2]
		if v == "" {
			v = x[3]
		}
		if v == "" {
			v = x[4]
		}
		m[strings.ToLower(x[1])] = html.UnescapeString(v)
	}
	return m
}

func parseForms(page string) []htmlForm {
	page = reScript.ReplaceAllString(page, " ")
	var out []htmlForm
	for _, f := range reFormTag.FindAllStringSubmatch(page, -1) {
		fa := attrsOf(f[1])
		form := htmlForm{Action: fa["action"], Method: strings.ToUpper(fa["method"])}
		if form.Method == "" {
			form.Method = "GET"
		}
		for _, in := range reInputTag.FindAllStringSubmatch(f[2], -1) {
			at := attrsOf(in[2])
			typ := strings.ToLower(at["type"])
			if typ == "" && strings.ToLower(in[1]) == "input" {
				typ = "text"
			}
			hint := at["placeholder"] + " " + at["id"] + " " + at["autocomplete"] + " " + at["aria-label"]
			form.Inputs = append(form.Inputs, formInput{Name: at["name"], Type: typ, Value: at["value"], Hint: strings.ToLower(hint)})
		}
		out = append(out, form)
	}
	return out
}

func hasInput(f htmlForm, match func(formInput) bool) (formInput, bool) {
	for _, in := range f.Inputs {
		if in.Name != "" && match(in) {
			return in, true
		}
	}
	return formInput{}, false
}

func isTextish(t string) bool { return t == "text" || t == "password" || t == "search" || t == "" }

// pickLoginForm finds the secret-key form or the e-mail/password form.
func pickLoginForm(forms []htmlForm, mode string) (htmlForm, formInput, formInput, bool) {
	for _, f := range forms {
		if mode == "key" {
			if in, ok := hasInput(f, func(i formInput) bool {
				n := strings.ToLower(i.Name + " " + i.Hint)
				return isTextish(i.Type) && (strings.Contains(n, "key") || strings.Contains(n, "secret")) && !strings.Contains(n, "email")
			}); ok {
				return f, in, formInput{}, true
			}
		} else {
			em, ok1 := hasInput(f, func(i formInput) bool {
				n := strings.ToLower(i.Name + " " + i.Hint)
				return i.Type == "email" || strings.Contains(n, "email")
			})
			pw, ok2 := hasInput(f, func(i formInput) bool { return i.Type == "password" && !strings.Contains(strings.ToLower(i.Name+i.Hint), "key") })
			if ok1 && ok2 {
				return f, em, pw, true
			}
		}
	}
	return htmlForm{}, formInput{}, formInput{}, false
}

var reLoginMarkers = regexp.MustCompile(`(?i)log in with secret key|secret key login|log in with email`)

// annaLogin signs in with the secret key or e-mail and password and stores the resulting cookies.
func (a *App) annaLogin(ctx context.Context, mode, key, email, pass string) R {
	base := a.annaBase()
	jar := parseCookieString(a.effective().AnnaCookie)
	hdr := func() map[string]string {
		h := a.annaHeaders()
		h["Cookie"] = joinCookies(jar)
		if h["Cookie"] == "" {
			delete(h, "Cookie")
		}
		return h
	}
	page, e := fetchPageH(a, ctx, base+"/account", "login", hdr(), msgAnnaCheck)
	if e != nil {
		return fail(e)
	}
	form, in1, in2, ok := pickLoginForm(parseForms(page), mode)
	if !ok {
		a.saveDebug("anna_account.html", page)
		return fail(newErr("api", "Could not find the sign-in form on "+base+"/account. The page was saved to var/last_anna_account.html; you can paste browser cookies instead (Settings > Anna's Archive > Browser cookies)."))
	}
	vals := url.Values{}
	for _, in := range form.Inputs {
		if in.Name == "" || in.Type == "submit" || in.Type == "button" || in.Type == "checkbox" || in.Type == "radio" {
			continue
		}
		vals.Set(in.Name, in.Value)
	}
	if mode == "key" {
		vals.Set(in1.Name, key)
	} else {
		vals.Set(in1.Name, email)
		vals.Set(in2.Name, pass)
	}
	target := resolveURL(base+"/account", form.Action)
	if form.Action == "" || target == "" {
		target = base + "/account"
	}
	method := form.Method
	cur, body := target, vals.Encode()
	blk, tot := a.timeout("login")
	for hop := 0; hop < 6; hop++ {
		h := hdr()
		h["Referer"] = base + "/account"
		h["Origin"] = base
		o := reqOpts{Method: method, URL: cur, Headers: h, Block: blk, Total: tot}
		if method == "POST" {
			h["Content-Type"] = "application/x-www-form-urlencoded"
			o.Body = body
		} else if hop == 0 {
			o.URL = cur + "?" + body
		}
		r := a.rawDo(ctx, o)
		if r.Err != nil {
			return fail(r.Err)
		}
		mergeSetCookie(jar, r.Header)
		if looksLikeChallenge(r.Body) {
			return fail(newErr("blocked", msgAnnaCheck))
		}
		if isRedirect(r.Status) {
			cur = resolveURL(cur, r.Header.Get("Location"))
			method, body = "GET", ""
			if cur == "" {
				break
			}
			continue
		}
		break
	}
	// Check the result by asking for the account page again.
	cookie := joinCookies(jar)
	h := a.annaHeaders()
	h["Cookie"] = cookie
	after, e2 := fetchPageH(a, ctx, base+"/account", "login", h, msgAnnaCheck)
	if e2 != nil {
		return fail(e2)
	}
	if reLoginMarkers.MatchString(after) || cookie == "" {
		a.saveDebug("anna_account.html", after)
		return fail(newErr("auth", "Anna's Archive did not accept that sign-in. Check the key, or the e-mail and password. (Google sign-in cannot be done here: sign in on your computer and paste the cookies instead.)"))
	}
	a.mu.Lock()
	a.set.AnnaCookie = cookie
	a.mu.Unlock()
	a.saveSettings()
	return R{"ok": true}
}

// annaVerify reports whether the stored cookies still give a signed-in account page.
func (a *App) annaVerify(ctx context.Context) R {
	if a.effective().AnnaCookie == "" {
		return R{"ok": true, "signed_in": false, "message": "No cookies saved yet."}
	}
	page, e := fetchPageH(a, ctx, a.annaBase()+"/account", "login", a.annaHeaders(), msgAnnaCheck)
	if e != nil {
		return fail(e)
	}
	if reLoginMarkers.MatchString(page) {
		return R{"ok": true, "signed_in": false, "message": "The saved cookies are not signed in (or have expired)."}
	}
	return R{"ok": true, "signed_in": true, "message": "Signed in."}
}

// ------------------------------------------------------------------ servers

func (a *App) annaDiscover(ctx context.Context, apply bool) R {
	a.setProg("Checking Anna's Archive servers...")
	seen := map[string]bool{}
	var cands []string
	for _, s := range append([]string{a.annaBase()}, annaSeeds...) {
		s = normMirror(s)
		if s != "" && !seen[s] {
			seen[s] = true
			cands = append(cands, s)
		}
	}
	type res struct {
		URL    string `json:"url"`
		Status string `json:"status"` // ok | check | down
		MS     int    `json:"ms"`
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  []res
		done int
	)
	sem := make(chan struct{}, 5)
	hdr := a.annaHeaders()
	for _, c := range cands {
		wg.Add(1)
		sem <- struct{}{}
		go func(c string) {
			defer wg.Done()
			defer func() { <-sem }()
			start := time.Now()
			h := map[string]string{"Accept": "text/html"}
			for k, v := range hdr {
				h[k] = v
			}
			r := a.rawDo(ctx, reqOpts{URL: c + "/", Headers: h, Block: 8 * time.Second, Total: 12 * time.Second})
			st := "down"
			if r.Err == nil {
				switch {
				case looksLikeChallenge(r.Body):
					st = "check"
				case r.Status == 200 && strings.Contains(strings.ToLower(string(r.Body)), "anna"):
					st = "ok"
				case isRedirect(r.Status):
					st = "ok" // moved; fetchPage follows it
				}
			}
			mu.Lock()
			done++
			out = append(out, res{URL: c, Status: st, MS: int(time.Since(start) / time.Millisecond)})
			n := done
			mu.Unlock()
			a.setProg(strconv.Itoa(n) + " of " + strconv.Itoa(len(cands)))
		}(c)
	}
	wg.Wait()
	rank := map[string]int{"ok": 0, "check": 1, "down": 2}
	sort.Slice(out, func(i, j int) bool {
		if rank[out[i].Status] != rank[out[j].Status] {
			return rank[out[i].Status] < rank[out[j].Status]
		}
		return out[i].MS < out[j].MS
	})
	result := R{"ok": true, "servers": out}
	if len(out) > 0 && out[0].Status == "ok" {
		if apply {
			a.Handle("set", func(k string) string { return map[string]string{"key": "anna_base", "value": out[0].URL}[k] })
			result["applied"] = out[0].URL
		}
	} else {
		result["message"] = "No server could be read without a browser check. Paste your browser cookies in Settings > Anna's Archive."
	}
	return result
}

// ------------------------------------------------------------------ download chain

type probeRes struct {
	Status int
	CType  string
	Loc    string
	Body   string // only for HTML
}

// probe asks for a URL and reads the body only when it is a web page, so a file is never pulled in.
func (a *App) probe(ctx context.Context, u string, hdr map[string]string) (probeRes, *apiErr) {
	blk, tot := a.timeout("details")
	cctx, cancel := context.WithTimeout(ctx, tot+blk)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, "GET", escapeLoose(u), nil)
	if err != nil {
		return probeRes{}, newErr("net", err.Error())
	}
	req.Header.Set("User-Agent", a.userAgent())
	for k, v := range hdr {
		if k == "Cookie" && originOf(u) != originOf(a.annaBase()+"/") {
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := a.client().Do(req)
	if err != nil {
		return probeRes{}, classify(err, false)
	}
	defer resp.Body.Close()
	p := probeRes{Status: resp.StatusCode, CType: strings.ToLower(resp.Header.Get("Content-Type")), Loc: resp.Header.Get("Location")}
	if strings.Contains(p.CType, "text/html") {
		buf := make([]byte, 0, 64<<10)
		tmp := make([]byte, 32<<10)
		for len(buf) < 1<<20 {
			n, rerr := resp.Body.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if rerr != nil {
				break
			}
		}
		p.Body = string(buf)
	}
	return p, nil
}

type dlCand struct {
	URL   string
	Score int
}

var reGoodLabel = regexp.MustCompile(`(?i)download|fast|slow|partner|mirror|get this|get file|libgen|ipfs|direct`)
var reBadLink = regexp.MustCompile(`(?i)/account|/login|/register|/search|/donate|/faq|mailto:|javascript:|/blog|/contact|/datasets|/torrents|/llm|/copyright|/categories|/volunteering`)

func (a *App) downloadCandidates(page, pageURL string) []dlCand {
	page = reScript.ReplaceAllString(page, " ")
	var out []dlCand
	seen := map[string]bool{}
	for _, m := range reAnchor.FindAllStringSubmatch(page, -1) {
		href := m[1]
		if href == "" {
			href = m[2]
		}
		href = strings.TrimSpace(html.UnescapeString(href))
		if href == "" || strings.HasPrefix(href, "#") || reBadLink.MatchString(href) {
			continue
		}
		full := resolveURL(escapeLoose(pageURL), escapeLoose(href))
		if full == "" || seen[full] {
			continue
		}
		seen[full] = true
		label := strings.ToLower(textOf(m[3]))
		low := strings.ToLower(full)
		score := 0
		path := low
		if i := strings.IndexAny(path, "?#"); i >= 0 {
			path = path[:i]
		}
		if i := strings.LastIndex(path, "."); i >= 0 && bookExts[path[i+1:]] {
			score += 60
		}
		if strings.Contains(low, "/fast_download") || strings.Contains(low, "/fast-download") {
			score += 50
		}
		if strings.Contains(low, "/download") || strings.Contains(low, "/dl/") || strings.Contains(low, "/get/") {
			score += 30
		}
		if strings.Contains(low, "/slow_download") || strings.Contains(low, "/slow-download") {
			score += 20
		}
		if reGoodLabel.MatchString(label) {
			score += 15
		}
		if strings.Contains(label, "fast") {
			score += 10
		}
		if score > 0 {
			out = append(out, dlCand{URL: full, Score: score})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// followDownload walks from a book page's best download link to the real file (a non-HTML answer),
// up to five hops, carrying the saved cookies.
func (a *App) followDownload(ctx context.Context, pageBody, pageURL string) (string, *apiErr) {
	hdr := a.annaHeaders()
	tried := map[string]bool{}
	body, cur := pageBody, pageURL
	for hop := 0; hop < 5; hop++ {
		cands := a.downloadCandidates(body, cur)
		var next string
		for _, c := range cands {
			if !tried[c.URL] {
				next = c.URL
				break
			}
		}
		if next == "" {
			break
		}
		tried[next] = true
		// follow redirects of this candidate by hand
		u := next
		for r := 0; r < 5; r++ {
			p, e := a.probe(ctx, u, hdr)
			if e != nil {
				return "", e
			}
			if isRedirect(p.Status) {
				if nu := resolveURL(u, p.Loc); nu != "" && !reBadLink.MatchString(nu) {
					u = nu
					continue
				}
				break
			}
			if p.Status == 200 && p.CType != "" && !strings.Contains(p.CType, "text/html") {
				return u, nil
			}
			if p.Status == 200 && p.Body != "" {
				if looksLikeChallenge([]byte(p.Body)) {
					return "", newErr("blocked", msgAnnaCheck)
				}
				body, cur = p.Body, u
			}
			break
		}
	}
	return "", newErr("nodl", "Anna's Archive gave no direct file for this book. If you are not signed in, sign in under Settings > Anna's Archive; otherwise try another source.")
}
