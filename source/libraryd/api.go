package main

// The Z-library app API, ported from the zlibrary.koplugin api_* modules (v1.0.65).

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type R map[string]any

type Book struct {
	ID          string `json:"id"`
	Hash        string `json:"hash"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Year        string `json:"year,omitempty"`
	Format      string `json:"format,omitempty"`
	Size        string `json:"size,omitempty"`
	Lang        string `json:"lang,omitempty"`
	Rating      string `json:"rating,omitempty"`
	Href        string `json:"href,omitempty"`
	Cover       string `json:"cover,omitempty"`
	CoverFile   string `json:"cover_file,omitempty"`
	Description string `json:"description,omitempty"`
	Publisher   string `json:"publisher,omitempty"`
	Series      string `json:"series,omitempty"`
	Pages       string `json:"pages,omitempty"`
	Identifier  string `json:"identifier,omitempty"`
	CType       string `json:"ctype,omitempty"`
	DateDL      string `json:"date_download,omitempty"`
	DateSaved   string `json:"date_saved,omitempty"`
	Src         string `json:"src,omitempty"`
	Kind        string `json:"kind,omitempty"` // book | folder | file
	URL         string `json:"url,omitempty"`  // folder page or file link (folder sources)
	MD5         string `json:"md5,omitempty"`
	Edition     string `json:"edition,omitempty"`
	Volume      string `json:"volume,omitempty"`
	Categories  string `json:"categories,omitempty"`
	Quality     string `json:"quality,omitempty"`
	DateAdded   string `json:"date_added,omitempty"`
	Count       int    `json:"count,omitempty"` // books under an author entry
	DirectURL   string `json:"direct_url,omitempty"`
}

// nonZero hides the placeholder values the server sends for "unknown" ("0", "0.0").
func nonZero(s string) string {
	if s == "0" || s == "0.0" || s == "0.00" {
		return ""
	}
	return s
}

func usableCover(c string) string {
	u, err := url.Parse(c)
	if err != nil || u.Host == "" || u.Scheme == "" {
		return ""
	}
	if strings.Contains(u.Path, "//") { // the downloaded list names an empty collection folder
		return ""
	}
	return c
}

func normBook(m map[string]any) (Book, bool) {
	id := str(m["id"])
	if id == "" {
		return Book{}, false
	}
	b := Book{ID: id, Hash: str(m["hash"]), Title: str(m["title"]), Author: str(m["author"]),
		Year: nonZero(str(m["year"])), Format: strings.ToLower(str(m["extension"])), Lang: str(m["language"]),
		Rating: str(m["interestScore"]), Href: str(m["href"]), Cover: usableCover(str(m["cover"])),
		Description: str(m["description"]), Publisher: str(m["publisher"]), Series: str(m["series"]),
		Pages: str(m["pages"]), Identifier: str(m["identifier"]), CType: str(m["content_type"]),
		DateDL: str(m["date_download"]), DateSaved: str(m["date_saved"])}
	if b.Title == "" {
		b.Title = "Unknown Title"
	}
	if b.Author == "" {
		b.Author = "Unknown Author"
	}
	b.Edition = str(m["edition"])
	b.Volume = nonZero(str(m["volume"]))
	b.Pages = nonZero(b.Pages)
	b.Quality = nonZero(str(m["qualityScore"]))
	b.Rating = nonZero(b.Rating)
	b.DateAdded = str(m["dateAdded"])
	if b.DateAdded == "" {
		b.DateAdded = str(m["date_added"])
	}
	var cats []string
	for _, c := range asList(m["categories"]) {
		if cm := asMap(c); cm != nil {
			if n := str(cm["name"]); n != "" {
				cats = append(cats, n)
			}
		} else if n := str(c); n != "" {
			cats = append(cats, n)
		}
	}
	if len(cats) == 0 {
		if n := str(m["category"]); n != "" {
			cats = append(cats, n)
		}
	}
	b.Categories = strings.Join(cats, ", ")
	b.Size = str(m["filesizeString"])
	if b.Size == "" {
		if f, ok := num(m["filesize"]); ok && f > 0 {
			b.Size = humanSize(int64(f))
		}
	}
	return b, true
}

func booksFrom(v any) []Book {
	var out []Book
	for _, e := range asList(v) {
		if m := asMap(e); m != nil {
			if b, ok := normBook(m); ok {
				out = append(out, b)
			}
		}
	}
	return out
}

// ------------------------------------------------------------------ session / login

type loginEP struct {
	Label, Path string
	Fields      [][2]string
}

// Same endpoints, bodies and order as the plugin's Api.LOGIN_ENDPOINTS.
var loginEPs = []loginEP{
	{"rpc.php", "/rpc.php", [][2]string{{"isModal", "true"}, {"email", "{email}"}, {"password", "{password}"},
		{"site_mode", "books"}, {"action", "login"}, {"gg_json_mode", "1"}, {"redirectUrl", "{base}/"}}},
	{"/eapi/user/login", "/eapi/user/login", [][2]string{{"email", "{email}"}, {"password", "{password}"}}},
}

func (a *App) attemptLogin(ctx context.Context, ep loginEP, email, pass string) (uid, key string, e *apiErr, outcome string) {
	base := a.baseURL()
	if base == "" {
		return "", "", newErr("net", "No server address is set."), "no_answer"
	}
	var parts []string
	for _, f := range ep.Fields {
		v := strings.NewReplacer("{email}", email, "{password}", pass, "{base}", base).Replace(f[1])
		parts = append(parts, f[0]+"="+url.QueryEscape(v))
	}
	body := strings.Join(parts, "&")
	blk, tot := a.timeout("login")
	r := a.call(ctx, "POST", ep.Path, map[string]string{
		"Content-Type":     "application/x-www-form-urlencoded; charset=UTF-8",
		"Accept":           "application/json, text/javascript, */*; q=0.01",
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           base,
		"Referer":          base + "/",
	}, body, blk, tot)
	if r.Err != nil {
		if r.Err.Code == "blocked" {
			return "", "", r.Err, "blocked"
		}
		return "", "", r.Err, "no_answer"
	}
	data, ok := decodeJSON(r.Body)
	if !ok {
		return "", "", newErr("api", "Login failed: Invalid response format"), "declined"
	}
	sess := asMap(data["response"])
	if sess == nil {
		sess = asMap(data["user"])
	}
	if sess == nil {
		sess = map[string]any{}
	}
	uid = str(sess["id"])
	if uid == "" {
		uid = str(sess["user_id"])
	}
	key = str(sess["remix_userkey"])
	if key == "" {
		key = str(sess["user_key"])
	}
	if uid != "" && key != "" {
		return uid, key, nil, "session"
	}
	msg := str(sess["message"])
	if msg == "" {
		msg = errMessage(data)
	}
	if msg == "" {
		msg = "Login failed: Credentials rejected or invalid response"
	}
	return "", "", newErr("auth", msg), "declined"
}

func (a *App) login(ctx context.Context, email, pass string) (string, string, *apiErr) {
	uid, key, e, out := a.attemptLogin(ctx, loginEPs[0], email, pass)
	if out != "declined" {
		return uid, key, e
	}
	if isRateLimited(e.Msg) {
		return "", "", e
	}
	uid2, key2, e2, _ := a.attemptLogin(ctx, loginEPs[1], email, pass)
	if uid2 != "" {
		return uid2, key2, nil
	}
	if e2 != nil && isAuthMsg(e2.Msg) && !isAuthMsg(e.Msg) {
		return "", "", e2
	}
	return "", "", e
}

func (a *App) ensureLogin(ctx context.Context, force bool) *apiErr {
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	eff := a.effective()
	if !force && eff.UserID != "" && eff.UserKey != "" {
		return nil
	}
	if eff.Email == "" || eff.Password == "" {
		return newErr("auth", "Not signed in. Open Settings > Account and sign in.")
	}
	uid, key, e := a.login(ctx, eff.Email, eff.Password)
	if e != nil {
		return e
	}
	a.mu.Lock()
	a.set.UserID, a.set.UserKey = uid, key
	a.mu.Unlock()
	a.saveSettings()
	return nil
}

func (a *App) cookie() string {
	eff := a.effective()
	if eff.UserID == "" || eff.UserKey == "" {
		return ""
	}
	return "remix_userid=" + eff.UserID + "; remix_userkey=" + eff.UserKey
}

// authed runs one JSON call with the session, signing in first (or again) when needed.
func (a *App) authed(ctx context.Context, method, path, form, tkey string) (map[string]any, *apiErr) {
	blk, tot := a.timeout(tkey)
	for attempt := 0; attempt < 2; attempt++ {
		if a.cookie() == "" {
			if e := a.ensureLogin(ctx, false); e != nil {
				return nil, e
			}
		}
		h := map[string]string{"Accept": "application/json, text/javascript, */*; q=0.01", "Cookie": a.cookie()}
		if method == "POST" {
			h["Content-Type"] = "application/x-www-form-urlencoded; charset=UTF-8"
		}
		r := a.call(ctx, method, path, h, form, blk, tot)
		if r.Err != nil {
			return nil, r.Err
		}
		data, ok := decodeJSON(r.Body)
		if !ok {
			if r.Status >= 400 {
				return nil, newErr("api", fmt.Sprintf("HTTP error: %d", r.Status))
			}
			return nil, newErr("api", "Invalid response format from server")
		}
		msg := errMessage(data)
		if isAuthMsg(msg) {
			a.mu.Lock()
			a.set.UserID, a.set.UserKey = "", ""
			a.mu.Unlock()
			if attempt == 0 && a.effective().Email != "" {
				if e := a.ensureLogin(ctx, true); e != nil {
					return nil, e
				}
				continue
			}
			return nil, newErr("auth", "Z-library says you are signed out. Sign in again in Settings > Account.")
		}
		return data, nil
	}
	return nil, newErr("auth", "Sign-in failed")
}

func apiFail(d map[string]any, def string) *apiErr {
	if m := errMessage(d); m != "" {
		return newErr("api", m)
	}
	return newErr("api", def)
}

// ------------------------------------------------------------------ search and lists

func hasMore(d map[string]any, page, n int) bool {
	p := asMap(d["pagination"])
	if p == nil || n == 0 {
		return false
	}
	cur, ok1 := num(p["current"])
	tot, ok2 := num(p["total_pages"])
	return ok1 && ok2 && page == int(cur) && int(cur) < int(tot)
}

const apiLimit = 30

func (a *App) search(ctx context.Context, q string, page int, ctype string, langs, exts []string, order string) (R, *apiErr) {
	parts := []string{"message=" + url.QueryEscape(q), "page=" + strconv.Itoa(page), "limit=" + strconv.Itoa(apiLimit)}
	for i, l := range langs {
		parts = append(parts, fmt.Sprintf("languages[%d]=%s", i, url.QueryEscape(l)))
	}
	if ctype != "article" {
		for i, x := range exts {
			parts = append(parts, fmt.Sprintf("extensions[%d]=%s", i, url.QueryEscape(x)))
		}
	}
	if order != "" {
		parts = append(parts, "order="+url.QueryEscape(order))
	}
	if ctype == "article" {
		parts = append(parts, "content_type=article")
	}
	d, e := a.authed(ctx, "POST", "/eapi/book/search", strings.Join(parts, "&"), "search")
	if e != nil {
		return nil, e
	}
	if msg := errMessage(d); msg != "" && d["books"] == nil && d["exactMatch"] == nil {
		if msg == "Access denied" {
			return nil, newErr("auth", "Z-library refused the search because your sign-in no longer works. Sign in again in Settings > Account.")
		}
		return nil, newErr("api", "Search API error: "+msg)
	}
	list := d["books"]
	if em := asMap(d["exactMatch"]); (list == nil || len(asList(list)) == 0) && em != nil {
		list = em["books"]
	}
	books := booksFrom(list)
	total := 0
	if p := asMap(d["pagination"]); p != nil {
		if f, ok := num(p["total_items"]); ok {
			total = int(f)
		}
	} else if f, ok := num(d["exactBooksCount"]); ok {
		total = int(f)
	}
	more := len(books) >= apiLimit
	if total > 0 {
		more = page*apiLimit < total
	}
	return R{"books": books, "total": total, "page": page, "has_more": more}, nil
}

func (a *App) simpleBooks(ctx context.Context, path, tkey, def string) (R, *apiErr) {
	d, e := a.authed(ctx, "GET", path, "", tkey)
	if e != nil {
		return nil, e
	}
	if !isOne(d["success"]) || d["books"] == nil {
		return nil, apiFail(d, def)
	}
	return R{"books": booksFrom(d["books"]), "has_more": false}, nil
}

func (a *App) recommended(ctx context.Context) (R, *apiErr) {
	return a.simpleBooks(ctx, "/eapi/user/book/recommended", "recommended", "API returned an error for recommended books.")
}

func (a *App) popular(ctx context.Context, page int, langs, exts []string) (R, *apiErr) {
	if len(langs) > 0 || len(exts) > 0 {
		res, e := a.search(ctx, "", page, "book", langs, exts, "popular")
		if e == nil {
			return res, nil
		}
		if !(page == 1 && strings.Contains(e.Msg, "Access denied")) && e.Code != "auth" {
			return nil, e
		}
		fb, e2 := a.simpleBooks(ctx, "/eapi/book/most-popular", "popular", "API returned an error for most popular books.")
		if e2 != nil {
			return nil, e
		}
		fb["filters_ignored"] = true
		return fb, nil
	}
	return a.simpleBooks(ctx, "/eapi/book/most-popular", "popular", "API returned an error for most popular books.")
}

func (a *App) pagedUser(ctx context.Context, path string, page int, def string) (R, *apiErr) {
	d, e := a.authed(ctx, "GET", path, "", "popular")
	if e != nil {
		return nil, e
	}
	if !isOne(d["success"]) || d["books"] == nil || asMap(d["pagination"]) == nil {
		return nil, apiFail(d, def)
	}
	books := booksFrom(d["books"])
	return R{"books": books, "has_more": hasMore(d, page, len(books)), "page": page}, nil
}

func (a *App) favorites(ctx context.Context, page int) (R, *apiErr) {
	return a.pagedUser(ctx, fmt.Sprintf("/eapi/user/book/saved?page=%d&limit=%d&order=saved_date", page, apiLimit), page, "API returned an error for favorite books.")
}

func (a *App) downloaded(ctx context.Context, page int) (R, *apiErr) {
	return a.pagedUser(ctx, fmt.Sprintf("/eapi/user/book/downloaded?page=%d&limit=%d&order=date", page, apiLimit), page, "API returned an error for downloaded books.")
}

func (a *App) booklists(ctx context.Context) (R, *apiErr) {
	d, e := a.authed(ctx, "GET", "/papi/booklist/current-user/0", "", "popular")
	if e != nil {
		return nil, e
	}
	if !isOne(d["success"]) || d["list"] == nil {
		return nil, apiFail(d, "API returned an error for booklists.")
	}
	var lists []R
	for _, x := range asList(d["list"]) {
		m := asMap(x)
		if m == nil {
			continue
		}
		id, ok := num(m["id"])
		if !ok {
			continue
		}
		name := str(m["title"])
		if name == "" {
			name = "Untitled"
		}
		c, _ := num(m["books_count"])
		lists = append(lists, R{"id": int(id), "name": name, "count": int(c)})
	}
	return R{"lists": lists}, nil
}

func (a *App) booklistBooks(ctx context.Context, id, page int) (R, *apiErr) {
	d, e := a.authed(ctx, "GET", fmt.Sprintf("/papi/booklist/%d/get-books/%d", id, page), "", "popular")
	if e != nil {
		return nil, e
	}
	if !isOne(d["success"]) || d["books"] == nil {
		return nil, apiFail(d, "API returned an error for booklist books.")
	}
	var raw []any
	for _, x := range asList(d["books"]) {
		if m := asMap(x); m != nil && asMap(m["book"]) != nil {
			raw = append(raw, m["book"])
		}
	}
	books := booksFrom(raw)
	more := len(asList(d["books"])) >= 20
	if p := asMap(d["pagination"]); p != nil {
		if tot, ok := num(p["total_pages"]); ok {
			cur, ok2 := num(p["current"])
			if !ok2 {
				cur = float64(page)
			}
			more = int(cur) < int(tot)
		}
	}
	return R{"books": books, "has_more": more, "page": page}, nil
}

// ------------------------------------------------------------------ one book

func (a *App) details(ctx context.Context, id, hash string) (R, *apiErr) {
	d, e := a.authed(ctx, "GET", fmt.Sprintf("/eapi/book/%s/%s", url.PathEscape(id), url.PathEscape(hash)), "", "details")
	if e != nil {
		return nil, e
	}
	m := asMap(d["book"])
	if !isOne(d["success"]) || m == nil {
		return nil, apiFail(d, "API returned an error for book details.")
	}
	b, ok := normBook(m)
	if !ok {
		return nil, newErr("api", "Could not retrieve book details.")
	}
	if b.Hash == "" {
		b.Hash = hash
	}
	return R{"book": b}, nil
}

func (a *App) similar(ctx context.Context, id, hash string) (R, *apiErr) {
	return a.simpleBooks(ctx, fmt.Sprintf("/eapi/book/%s/%s/similar", url.PathEscape(id), url.PathEscape(hash)), "details", "No similar books found")
}

func (a *App) comments(ctx context.Context, id string) (R, *apiErr) {
	blk, tot := a.timeout("comments")
	r := a.call(ctx, "GET", "/papi/comments/book/"+url.PathEscape(id)+"/0",
		map[string]string{"Accept": "application/json", "Cookie": a.cookie()}, "", blk, tot)
	if r.Err != nil {
		return nil, r.Err
	}
	d, ok := decodeJSON(r.Body)
	if !ok {
		return nil, newErr("api", "Failed to parse book comments response.")
	}
	if !isOne(d["success"]) {
		return nil, apiFail(d, "API returned an error for book comments.")
	}
	all := asList(d["comments"])
	kids := map[string][]map[string]any{}
	var roots []map[string]any
	for _, x := range all {
		m := asMap(x)
		if m == nil {
			continue
		}
		if pid := str(m["parent_id"]); pid != "" && pid != "0" {
			kids[pid] = append(kids[pid], m)
		} else {
			roots = append(roots, m)
		}
	}
	if len(roots) == 0 {
		for _, x := range all {
			if m := asMap(x); m != nil {
				roots = append(roots, m)
			}
		}
		kids = map[string][]map[string]any{}
	}
	var out []R
	var walk func(m map[string]any, depth int)
	walk = func(m map[string]any, depth int) {
		if len(out) >= 80 {
			return
		}
		u := asMap(m["user"])
		name := "Anonymous"
		prem := false
		if u != nil {
			if s := str(u["name"]); s != "" {
				name = s
			}
			prem = isOne(u["isPremium"])
		}
		date := str(m["dateRelative"])
		if date == "" {
			date = str(m["date"])
		}
		out = append(out, R{"name": name, "premium": prem, "date": date, "text": str(m["text"]), "depth": depth})
		for _, c := range kids[str(m["id"])] {
			walk(c, depth+1)
		}
	}
	for _, m := range roots {
		walk(m, 0)
	}
	return R{"comments": out}, nil
}

func (a *App) favMutate(ctx context.Context, id, verb, def string) *apiErr {
	d, e := a.authed(ctx, "GET", "/eapi/user/book/"+url.PathEscape(id)+"/"+verb, "", "details")
	if e != nil {
		return e
	}
	if !isOne(d["success"]) {
		return apiFail(d, def)
	}
	return nil
}

func (a *App) favIDSet(ctx context.Context, fresh bool) (map[string]bool, *apiErr) {
	a.mu.Lock()
	if !fresh && a.favIDs != nil && time.Since(a.favAt) < 5*time.Minute {
		s := a.favIDs
		a.mu.Unlock()
		return s, nil
	}
	a.mu.Unlock()
	ids := map[string]bool{}
	for page := 1; page <= 40; page++ {
		d, e := a.authed(ctx, "GET", fmt.Sprintf("/eapi/user/book/saved?order=saved_date&page=%d&limit=%d", page, apiLimit), "", "popular")
		if e != nil {
			return nil, e
		}
		if !isOne(d["success"]) {
			return nil, apiFail(d, "API returned an error for favorite-book IDs.")
		}
		list := asList(d["books"])
		for _, x := range list {
			if m := asMap(x); m != nil {
				ids[str(m["id"])] = true
			}
		}
		more := len(list) >= apiLimit
		if p := asMap(d["pagination"]); p != nil {
			cur, ok1 := num(p["current"])
			tot, ok2 := num(p["total_pages"])
			if ok1 && ok2 {
				more = int(cur) < int(tot)
			}
		}
		if !more || len(list) == 0 {
			break
		}
	}
	a.mu.Lock()
	a.favIDs, a.favAt = ids, time.Now()
	a.mu.Unlock()
	return ids, nil
}

func (a *App) quota(ctx context.Context) (int, int, *apiErr) {
	d, e := a.authed(ctx, "GET", "/eapi/user/profile", "", "details")
	if e != nil {
		return 0, 0, e
	}
	u := asMap(d["user"])
	if !isOne(d["success"]) || u == nil || u["downloads_today"] == nil {
		return 0, 0, apiFail(d, "API returned an error for download quota status.")
	}
	t, _ := num(u["downloads_today"])
	l, _ := num(u["downloads_limit"])
	a.mu.Lock()
	a.quotaToday, a.quotaLimit = int(t), int(l)
	a.mu.Unlock()
	return int(t), int(l), nil
}

type dlLink struct{ Link, Ext, Author string }

func (a *App) downloadLink(ctx context.Context, id, hash string) (dlLink, *apiErr) {
	d, e := a.authed(ctx, "GET", fmt.Sprintf("/eapi/book/%s/%s/file", url.PathEscape(id), url.PathEscape(hash)), "", "details")
	if e != nil {
		return dlLink{}, e
	}
	f := asMap(d["file"])
	if !isOne(d["success"]) || f == nil {
		return dlLink{}, apiFail(d, "API returned an error for download link.")
	}
	link := str(f["downloadLink"])
	if link == "" {
		if v, ok := f["allowDownload"].(bool); ok && !v {
			return dlLink{}, newErr("limit", "Download limit reached. Please try again later or check your account.")
		}
		return dlLink{}, newErr("api", "No download link provided in API response.")
	}
	return dlLink{Link: link, Ext: strings.ToLower(str(f["extension"])), Author: str(f["author"])}, nil
}

// ------------------------------------------------------------------ covers

// prefetchCovers saves the covers of books to data/covers (6 at a time, at most ~8 s in all).
func (a *App) prefetchCovers(ctx context.Context, books []Book) {
	dir := filepath.Join(a.data, "covers")
	os.MkdirAll(dir, 0o755)
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	blk, tot := a.timeout("cover")
	for i := range books {
		b := &books[i]
		name := sanitizeName(b.ID) + ".jpg"
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			b.CoverFile = "covers/" + name
			continue
		}
		if b.Cover == "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(b *Book, p, name string) {
			defer wg.Done()
			defer func() { <-sem }()
			r := a.rawDo(cctx, reqOpts{URL: b.Cover, Block: blk, Total: tot})
			if r.Err == nil && r.Status == 200 && len(r.Body) > 0 && !looksLikeChallenge(r.Body) {
				if writeFileAtomic(p, r.Body) == nil {
					b.CoverFile = "covers/" + name
				}
			}
		}(b, p, name)
	}
	wg.Wait()
}

func sortedKeys(m map[string]bool) []string {
	var k []string
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}

// coversAsync names each book's cover file now and downloads the missing ones in the background
// (4 at a time), so a list never waits for pictures.
func (a *App) coversAsync(books []Book) {
	dir := filepath.Join(a.data, "covers")
	os.MkdirAll(dir, 0o755)
	type job struct{ url, path string }
	var jobs []job
	for i := range books {
		b := &books[i]
		if b.Cover == "" {
			continue
		}
		name := sanitizeName(b.ID) + ".jpg"
		b.CoverFile = "covers/" + name
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			continue
		}
		jobs = append(jobs, job{b.Cover, p})
	}
	if len(jobs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		blk, tot := a.timeout("cover")
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, j := range jobs {
			wg.Add(1)
			sem <- struct{}{}
			go func(j job) {
				defer wg.Done()
				defer func() { <-sem }()
				r := a.rawDo(ctx, reqOpts{URL: j.url, Block: blk, Total: tot})
				if r.Err == nil && r.Status == 200 && len(r.Body) > 0 && !looksLikeChallenge(r.Body) {
					writeFileAtomic(j.path, r.Body)
				}
			}(j)
		}
		wg.Wait()
	}()
}
