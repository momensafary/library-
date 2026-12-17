package main

// Extra book sources besides Z-Library:
//   "anna"  - Anna's Archive (HTML search + book pages, read like a browser would)
//   custom  - "folder" sources: any web page that lists folders and book files as links,
//             e.g. http://www.islamport.com/kindle/ (browse folders, filter by name, download files)

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type SourceDef struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"` // "folder"
	URL          string `json:"url"`
	IndexBooks   bool   `json:"index_books"`   // index book folders and files
	IndexAuthors bool   `json:"index_authors"` // index author folders and tag books with their author
	IndexDepth   int    `json:"index_depth"`   // how many folder levels to read (1-5)
	AuthorLevel  int    `json:"author_level"`  // which folder level holds authors (0 = none)
	Configured   bool   `json:"configured"`    // the index choices were set (by the site analysis or by hand)
	IndexOPF     bool   `json:"index_opf"`     // read each book folder's .opf metadata file for the author
	IndexedAt    int64  `json:"indexed_at"`
	IndexCount   int    `json:"index_count"`
	Notes        string `json:"notes,omitempty"`
}

const defaultAnnaBase = "https://annas-archive.is"

var metaExts = map[string]bool{"opf": true}

var bookExts = map[string]bool{"azw3": true, "azw": true, "epub": true, "mobi": true, "pdf": true, "txt": true,
	"fb2": true, "djvu": true, "djv": true, "cbz": true, "cbr": true, "rtf": true, "doc": true, "docx": true, "kfx": true, "prc": true}

var (
	reAnchor = regexp.MustCompile(`(?is)<a\s[^>]*?href\s*=\s*(?:"([^"]*)"|'([^']*)')[^>]*>(.*?)</a>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]*>`)
	reSpace  = regexp.MustCompile(`\s+`)
	reScript = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reMD5    = regexp.MustCompile(`\b[a-f0-9]{32}\b`)
	reSize   = regexp.MustCompile(`^[0-9][0-9.,]*\s?(B|KB|MB|GB|TB)$`)
	reYear   = regexp.MustCompile(`^(1[0-9]|20)[0-9]{2}$`)
	reImg    = regexp.MustCompile(`(?is)<img\s[^>]*?src\s*=\s*"([^"]+)"`)
)

func textOf(s string) string {
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

// escapeLoose percent-encodes what a URL may not contain (spaces, non-ASCII ...), leaving existing %XX alone.
func escapeLoose(s string) string {
	var b strings.Builder
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c > 0x20 && c < 0x7f && !strings.ContainsRune("\"<>\\^`{|}", rune(c)) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func fetchPage(a *App, ctx context.Context, u, tkey string) (string, *apiErr) {
	return fetchPageH(a, ctx, u, tkey, nil, "")
}

// fetchPageH reads a page as text. hdr adds headers (a Cookie is only sent to the page's own site);
// challengeMsg is what to say when the site answers with a browser check instead of the page.
func fetchPageH(a *App, ctx context.Context, u, tkey string, hdr map[string]string, challengeMsg string) (string, *apiErr) {
	blk, tot := a.timeout(tkey)
	cur := escapeLoose(u)
	start := originOf(cur)
	for hop := 0; hop < 5; hop++ {
		h := map[string]string{"Accept": "text/html,application/xhtml+xml,*/*;q=0.8"}
		for k, v := range hdr {
			if k == "Cookie" && originOf(cur) != start {
				continue
			}
			h[k] = v
		}
		r := a.rawDo(ctx, reqOpts{URL: cur, Block: blk, Total: tot, Headers: h})
		if r.Err != nil {
			return "", r.Err
		}
		if isRedirect(r.Status) {
			nu := resolveURL(cur, r.Header.Get("Location"))
			if nu == "" {
				return "", newErr("net", "Bad redirect from server")
			}
			cur = escapeLoose(nu)
			continue
		}
		if looksLikeChallenge(r.Body) {
			if challengeMsg == "" {
				challengeMsg = "This site is showing a browser check that this app cannot pass."
			}
			return "", newErr("blocked", challengeMsg)
		}
		if r.Status >= 400 {
			return "", newErr("api", "The site answered with an error ("+strconv.Itoa(r.Status)+").")
		}
		return string(r.Body), nil
	}
	return "", newErr("net", "Too many redirects")
}

// ------------------------------------------------------------------ folder sources

func normSearch(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r == 0x640 || (r >= 0x64B && r <= 0x65F) || r == 0x670: // tatweel + Arabic marks
			continue
		case r == 0x623 || r == 0x625 || r == 0x622 || r == 0x671:
			r = 0x627
		case r == 0x649 || r == 0x626:
			r = 0x64A
		case r == 0x629:
			r = 0x647
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (a *App) sourceByID(id string) (SourceDef, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.set.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return SourceDef{}, false
}

type folderCacheEnt struct {
	list []Book
	at   time.Time
}

// parseFolder turns one listing page into entries: Kind "folder" (URL = page to open) or "file"
// (URL = file to download, Format = extension).
func parseFolder(body, pageURL string, src SourceDef) []Book {
	body = reScript.ReplaceAllString(body, " ")
	var out []Book
	seen := map[string]bool{}
	baseOrigin := originOf(pageURL)
	rootPath := ""
	if ru, err := url.Parse(escapeLoose(src.URL)); err == nil {
		rootPath = ru.Path
	}
	srcDir := src.URL
	if i := strings.LastIndex(srcDir, "/"); i > len("https://") {
		srcDir = srcDir[:i+1]
	}
	for _, m := range reAnchor.FindAllStringSubmatch(body, -1) {
		href := m[1]
		if href == "" {
			href = m[2]
		}
		href = strings.TrimSpace(html.UnescapeString(href))
		lowh := strings.ToLower(href)
		if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(lowh, "javascript:") || strings.HasPrefix(lowh, "mailto:") {
			continue
		}
		full := resolveURL(escapeLoose(pageURL), escapeLoose(href))
		label := textOf(m[3])
		// A file name in the link text ("book.azw3") marks a file; its address is kept literally ("./" and
		// "//" included), as the site writes it: a relative link is added to the source's own folder.
		textExt := ""
		if i := strings.LastIndex(label, "."); i > 0 && len(label)-i <= 6 {
			textExt = strings.ToLower(label[i+1:])
		}
		pu0, err0 := url.Parse(full)
		if err0 != nil {
			continue
		}
		low0 := strings.ToLower(pu0.Path)
		pathExt := ""
		if i := strings.LastIndex(low0, "."); i >= 0 && i > strings.LastIndex(low0, "/") {
			pathExt = low0[i+1:]
		}
		isFile := bookExts[pathExt] || metaExts[pathExt] || (!strings.Contains(href, "dir=") && (bookExts[textExt] || metaExts[textExt]))
		if isFile {
			fileURL := full
			if !strings.HasPrefix(lowh, "http://") && !strings.HasPrefix(lowh, "https://") {
				if strings.HasPrefix(href, "/") {
					fileURL = originOf(srcDir) + href
				} else {
					fileURL = srcDir + href
				}
				fileURL = escapeLoose(fileURL)
			}
			ext := pathExt
			if !(bookExts[ext] || metaExts[ext]) {
				ext = textExt
			}
			if seen[fileURL] {
				continue
			}
			name := label
			if name == "" {
				name = pu0.Path[strings.LastIndex(pu0.Path, "/")+1:]
			}
			name = strings.TrimSuffix(name, "."+ext)
			seen[fileURL] = true
			out = append(out, Book{ID: fileURL, Title: name, Format: ext, Kind: "file", URL: fileURL, Src: src.ID})
			continue
		}
		if seen[full] {
			continue
		}
		pu := pu0
		isDir := strings.Contains(pu.RawQuery, "dir=") || strings.HasSuffix(pu.Path, "/")
		if isDir && label != "" && !strings.EqualFold(label, "home") && !strings.EqualFold(label, "parent directory") && !strings.HasPrefix(label, "..") {
			if baseOrigin != "" && !sameHost(originOf(full), baseOrigin) {
				continue
			}
			if rootPath != "" && !strings.HasPrefix(pu.Path, rootPath) { // stay inside the source
				continue
			}
			if sameURL(full, pageURL) {
				continue
			}
			seen[full] = true
			out = append(out, Book{ID: full, Title: label, Kind: "folder", URL: full, Src: src.ID})
		}
	}
	return out
}

// folderList reads one page of a folder source, filtered by name and cut into chunks.
func (a *App) folderList(ctx context.Context, src SourceDef, pageURL, filter string, page int) (R, *apiErr) {
	if pageURL == "" {
		pageURL = src.URL
	}
	a.mu.Lock()
	ce, ok := a.fcache[pageURL]
	a.mu.Unlock()
	var out []Book
	if ok && time.Since(ce.at) < 5*time.Minute {
		out = ce.list
	} else {
		body, e := fetchPage(a, ctx, pageURL, "popular")
		if e != nil {
			return nil, e
		}
		out = parseFolder(body, pageURL, src)
		a.mu.Lock()
		if a.fcache == nil || len(a.fcache) > 8 {
			a.fcache = map[string]folderCacheEnt{}
		}
		a.fcache[pageURL] = folderCacheEnt{list: out, at: time.Now()}
		a.mu.Unlock()
	}
	total := len(out)
	if f := normSearch(filter); f != "" {
		var keep []Book
		for _, b := range out {
			if strings.Contains(normSearch(b.Title), f) {
				keep = append(keep, b)
			}
		}
		out = keep
	}
	crumb := ""
	if pu, err := url.Parse(escapeLoose(pageURL)); err == nil {
		if d := pu.Query().Get("dir"); d != "" {
			crumb = strings.Trim(strings.TrimPrefix(d, "."), "/")
		}
	}
	const per = 60 // the page shows a few at a time; hand them over in chunks so huge folders stay light
	start := (page - 1) * per
	if start > len(out) {
		start = len(out)
	}
	end := start + per
	more := end < len(out)
	if end > len(out) {
		end = len(out)
	}
	return R{"books": out[start:end], "has_more": more, "page": page, "total": len(out), "all": total, "crumb": crumb, "page_url": pageURL}, nil
}

// sameHost: origins compared without a leading "www." (the site answers on both).
func sameHost(a, b string) bool {
	strip := func(s string) string { return strings.Replace(strings.Replace(s, "://www.", "://", 1), "https://", "http://", 1) }
	return strip(a) == strip(b)
}

func sameURL(a, b string) bool {
	ua, e1 := url.Parse(escapeLoose(a))
	ub, e2 := url.Parse(escapeLoose(b))
	if e1 != nil || e2 != nil {
		return a == b
	}
	return ua.Host == ub.Host && strings.TrimRight(ua.Path, "/") == strings.TrimRight(ub.Path, "/") && ua.Query().Get("dir") == ub.Query().Get("dir")
}

// ------------------------------------------------------------------ Anna's Archive

func (a *App) annaBase() string {
	if b := strings.TrimRight(strings.TrimSpace(a.effective().AnnaBase), "/"); b != "" {
		return b
	}
	return defaultAnnaBase
}

var annaExts = map[string]bool{"PDF": true, "EPUB": true, "MOBI": true, "AZW3": true, "AZW": true, "DJVU": true, "FB2": true, "TXT": true, "RTF": true, "CBZ": true, "CBR": true, "DOCX": true, "DOC": true}

var reBookAnchor = regexp.MustCompile(`(?is)<a\s[^>]*?href\s*=\s*"(?:https?://[^"/]+)?/books/([^"#?]+)"[^>]*>`)

// textLines turns markup into text lines, one per element boundary.
func textLines(markup string) []string {
	markup = strings.NewReplacer("</", "\n</", "<br", "\n<br").Replace(markup)
	raw := strings.Split(reTag.ReplaceAllString(markup, "\n"), "\n")
	var out []string
	for _, l := range raw {
		l = strings.TrimSpace(reSpace.ReplaceAllString(html.UnescapeString(l), " "))
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// parseMeta reads "James Clear · 2018 · PDF · 5.9 MB · Books catalog" into a Book.
func parseMeta(line string, b *Book) {
	toks := strings.Split(line, " · ")
	if len(toks) < 2 {
		return
	}
	if b.Author == "" || b.Author == "Unknown author" {
		b.Author = strings.TrimSpace(toks[0])
	}
	for _, t := range toks[1:] {
		t = strings.TrimSpace(t)
		switch {
		case reYear.MatchString(t):
			b.Year = t
		case annaExts[strings.ToUpper(t)]:
			b.Format = strings.ToLower(t)
		case reSize.MatchString(t):
			if t != "1 B" && t != "0 B" {
				b.Size = t
			}
		}
	}
}

// parseAnnaList reads search / featured pages: a heading link to /books/<slug>, then the meta line.
func (a *App) parseAnnaList(body string) []Book {
	body = reScript.ReplaceAllString(body, " ")
	locs := reBookAnchor.FindAllStringSubmatchIndex(body, -1)
	type ent struct{ first, head int }
	order := []string{}
	ents := map[string]*ent{}
	for _, l := range locs {
		slug := body[l[2]:l[3]]
		isHead := false
		from := l[0] - 120
		if from < 0 {
			from = 0
		}
		ctx := strings.ToLower(body[from:l[0]])
		if i := strings.LastIndex(ctx, "<h"); i >= 0 && !strings.Contains(ctx[i:], "</h") {
			isHead = true
		}
		e := ents[slug]
		if e == nil {
			e = &ent{first: l[0], head: -1}
			ents[slug] = e
			order = append(order, slug)
		}
		if isHead && e.head < 0 {
			e.head = l[0]
		}
	}
	var out []Book
	for i, slug := range order {
		e := ents[slug]
		start := e.first
		if e.head >= 0 {
			start = e.head
		}
		end := len(body)
		if i+1 < len(order) {
			end = ents[order[i+1]].first
		}
		if end < start {
			end = len(body)
		}
		seg := body[start:end]
		if len(seg) > 4000 {
			seg = seg[:4000]
		}
		lines := textLines(seg)
		b := Book{ID: slug, Href: "/books/" + slug, Kind: "book", Src: "anna", Author: "Unknown author"}
		li := 0
		if len(lines) > 0 {
			b.Title = lines[0]
			li = 1
		}
		for ; li < len(lines); li++ {
			l := lines[li]
			if strings.Contains(l, " · ") && b.Format == "" && b.Year == "" && b.Size == "" {
				parseMeta(l, &b)
				continue
			}
			if strings.HasPrefix(l, "Publisher:") {
				b.Publisher = strings.TrimSpace(strings.TrimPrefix(l, "Publisher:"))
				continue
			}
			if b.Description == "" && len(l) > 60 {
				b.Description = l
			}
		}
		if b.Title == "" {
			continue
		}
		// first anchor of the card holds the cover image
		if im := reImg.FindStringSubmatch(body[e.first:minInt(len(body), e.first+800)]); im != nil && strings.HasPrefix(im[1], "http") {
			b.Cover = usableCover(im[1])
		}
		out = append(out, b)
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (a *App) annaSearch(ctx context.Context, q string, page int, exts []string, order string) (R, *apiErr) {
	v := url.Values{}
	v.Set("q", q)
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(exts) == 1 {
		v.Set("ext", strings.ToLower(exts[0]))
	}
	if order == "titleA" {
		v.Set("sort", "title")
	} else if order == "filesizeA" {
		v.Set("sort", "smallest")
	}
	body, e := a.annaGet(ctx, "/search?"+v.Encode(), "search")
	if e != nil {
		return nil, e
	}
	books := a.parseAnnaList(body)
	if len(books) == 0 {
		a.saveDebug("anna_search.html", body)
	}
	if len(exts) > 1 { // the site takes one format: filter the rest here
		var keep []Book
		for _, b := range books {
			for _, x := range exts {
				if strings.EqualFold(x, b.Format) {
					keep = append(keep, b)
					break
				}
			}
		}
		books = keep
	}
	more := strings.Contains(body, "page="+strconv.Itoa(page+1))
	return R{"books": books, "has_more": more, "page": page, "total": 0}, nil
}

func (a *App) annaFeatured(ctx context.Context) (R, *apiErr) {
	body, e := a.annaGet(ctx, "/", "popular")
	if e != nil {
		return nil, e
	}
	fb := a.parseAnnaList(body)
	if len(fb) == 0 {
		a.saveDebug("anna_home.html", body)
	}
	return R{"books": fb, "has_more": false, "page": 1}, nil
}

var reMetaOG = regexp.MustCompile(`(?is)<meta[^>]+property="og:(title|image)"[^>]+content="([^"]*)"`)

func valueAfter(lines []string, label string) string {
	for i, l := range lines {
		if l == label && i+1 < len(lines) {
			return lines[i+1]
		}
	}
	return ""
}

func (a *App) annaDetails(ctx context.Context, slug string) (R, *apiErr) {
	base := a.annaBase()
	body, e := a.annaGet(ctx, "/books/"+slug, "details")
	if e != nil {
		return nil, e
	}
	b := Book{ID: slug, Href: "/books/" + slug, Kind: "book", Src: "anna", Author: "Unknown author"}
	for _, m := range reMetaOG.FindAllStringSubmatch(body, -1) {
		if m[1] == "title" && b.Title == "" {
			t := html.UnescapeString(m[2])
			if i := strings.LastIndex(t, " | "); i >= 0 {
				t = t[:i]
			}
			if i := strings.LastIndex(t, " by "); i >= 0 {
				b.Author = strings.TrimSpace(t[i+4:])
				t = t[:i]
			}
			b.Title = strings.TrimSpace(t)
		}
		if m[1] == "image" && b.Cover == "" {
			b.Cover = usableCover(html.UnescapeString(m[2]))
		}
	}
	clean := reScript.ReplaceAllString(body, " ")
	lines := textLines(clean)
	for _, l := range lines {
		// "English · PDF · 5.9 MB · 2018 · Book (non-fiction) · Books catalog"
		if strings.Contains(l, " · ") && len(l) < 200 && b.Format == "" {
			toks := strings.Split(l, " · ")
			for _, t := range toks {
				t = strings.TrimSpace(t)
				switch {
				case reYear.MatchString(t):
					b.Year = t
				case annaExts[strings.ToUpper(t)]:
					b.Format = strings.ToLower(t)
				case reSize.MatchString(t):
					b.Size = t
				}
			}
			if b.Format != "" && len(toks) > 0 {
				b.Lang = strings.TrimSpace(toks[0])
			}
		}
	}
	b.Publisher = valueAfter(lines, "Publisher")
	b.Pages = valueAfter(lines, "Pages")
	b.Identifier = valueAfter(lines, "ISBN")
	b.Series = ""
	if m := reMD5.FindString(body); m != "" {
		b.MD5 = m
	}
	b.DirectURL = a.annaDirectLink(body, base)
	if b.Title == "" {
		return nil, newErr("api", "Could not read this book page.")
	}
	return R{"book": b}, nil
}

// annaDirectLink: an anchor on the book page that really points at a file (not the login page).
func (a *App) annaDirectLink(body, base string) string {
	for _, m := range reAnchor.FindAllStringSubmatch(body, -1) {
		href := m[1]
		if href == "" {
			href = m[2]
		}
		href = html.UnescapeString(strings.TrimSpace(href))
		low := strings.ToLower(href)
		if href == "" || strings.Contains(low, "/account") || strings.HasPrefix(low, "#") || strings.HasPrefix(low, "javascript") || strings.Contains(low, "/search?") {
			continue
		}
		path := low
		if i := strings.IndexAny(path, "?#"); i >= 0 {
			path = path[:i]
		}
		ext := ""
		if i := strings.LastIndex(path, "."); i >= 0 {
			ext = path[i+1:]
		}
		if bookExts[ext] || strings.Contains(low, "/download/") || strings.Contains(low, "/fast_download/") {
			if u := resolveURL(base+"/", href); u != "" {
				return u
			}
		}
	}
	return ""
}

// annaResolveDownload: member key (official fast-download API) first, then the page's own download links,
// followed hop by hop with the saved cookies.
func (a *App) annaResolveDownload(ctx context.Context, d *DL) (string, *apiErr) {
	body, e := a.annaGet(ctx, "/books/"+d.ID, "details")
	if e != nil {
		return "", e
	}
	base := a.annaBase() // may have switched to a server that answers
	if key := a.effective().AnnaKey; key != "" {
		if m := reMD5.FindString(body); m != "" {
			u := base + "/dyn/api/fast_download.json?md5=" + m + "&key=" + url.QueryEscape(key)
			blk, tot := a.timeout("details")
			r := a.rawDo(ctx, reqOpts{URL: u, Block: blk, Total: tot})
			if r.Err == nil {
				if j, ok := decodeJSON(r.Body); ok {
					if link := str(j["download_url"]); link != "" {
						return link, nil
					}
				}
			}
		}
	}
	return a.followDownload(ctx, body, base+"/books/"+d.ID)
}

// annaGet reads a page of the current server; if that server is unreachable or shows a browser check,
// the other known servers are tried (a few, in turn) and the one that answers becomes the current server.
func (a *App) annaGet(ctx context.Context, path, tkey string) (string, *apiErr) {
	cur := a.annaBase()
	body, e := fetchPageH(a, ctx, cur+path, tkey, a.annaHeaders(), msgAnnaCheck)
	if e == nil {
		return body, nil
	}
	retryable := e.Code == "blocked" || e.Code == "net" || e.Code == "dns" || e.Code == "timeout"
	if !a.effective().AnnaAutoSwitch || !retryable {
		if retryable {
			e = newErr(e.Code, strings.TrimPrefix(strings.TrimPrefix(cur, "https://"), "http://")+": "+e.Msg+" (Settings > Anna's Archive > Check all servers, or turn on switching servers automatically.)")
		}
		return "", e // the server you chose stays the server you chose
	}
	tried := 0
	for _, seed := range annaSeeds {
		seed = normMirror(seed)
		if seed == cur || ctx.Err() != nil {
			continue
		}
		if tried++; tried > 4 {
			break
		}
		a.setProg("Trying " + seed + "...")
		if b2, e2 := fetchPageH(a, ctx, seed+path, tkey, a.annaHeaders(), msgAnnaCheck); e2 == nil {
			a.mu.Lock()
			a.set.AnnaBase = seed
			a.mu.Unlock()
			a.saveSettings()
			return b2, nil
		}
	}
	return "", e
}
