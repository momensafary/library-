package main

// Downloading books: queue, link lookup, streaming to "<name>.downloading", filing into the
// category / author folders, as in the plugin's download.lua.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

type DL struct {
	ID     string `json:"id"`
	Hash   string `json:"hash"`
	Title  string `json:"title"`
	Author string `json:"author"`
	Format string `json:"format"`
	Src    string `json:"src,omitempty"`
	URL    string `json:"url,omitempty"`
	Cat    string `json:"cat,omitempty"`
	Sub    string `json:"sub,omitempty"`
	State  string `json:"state"` // queued | link | downloading | done | error | cancelled
	Bytes  int64  `json:"bytes"`
	Total  int64  `json:"total"`
	Path   string `json:"path,omitempty"`
	Err    string `json:"error,omitempty"`
	Code   string `json:"code,omitempty"`
}

func (a *App) enqueue(d *DL) {
	if d.ID == "" {
		return
	}
	a.mu.Lock()
	for _, x := range a.dls {
		if x.ID == d.ID && (x.State == "queued" || x.State == "link" || x.State == "downloading") {
			a.mu.Unlock()
			return
		}
	}
	a.dls = append(a.dls, d)
	a.mu.Unlock()
	select {
	case a.dlCh <- d:
	default:
		a.update(d, func() { d.State, d.Err = "error", "Download queue is full" })
	}
	a.touch()
}

func (a *App) update(d *DL, f func()) { a.mu.Lock(); f(); a.mu.Unlock() }

func (a *App) cancelDownload(id string) {
	a.mu.Lock()
	var cur *DL
	for _, d := range a.dls {
		if d.ID == id && (d.State == "queued" || d.State == "link" || d.State == "downloading") {
			if d.State == "queued" {
				d.State = "cancelled"
			} else {
				cur = d
			}
		}
	}
	cancel := a.dlCancel
	a.mu.Unlock()
	if cur != nil && cancel != nil {
		cancel()
	}
	a.touch()
}

func (a *App) clearFinished() {
	a.mu.Lock()
	var keep []*DL
	for _, d := range a.dls {
		if d.State == "queued" || d.State == "link" || d.State == "downloading" {
			keep = append(keep, d)
		}
	}
	a.dls = keep
	a.mu.Unlock()
	a.touch()
}

func (a *App) dlWorker() {
	for d := range a.dlCh {
		a.mu.Lock()
		skip := d.State == "cancelled"
		a.mu.Unlock()
		if skip {
			continue
		}
		a.runDownload(d)
		a.touch()
	}
}

func usableFormat(f string) string {
	f = strings.ToLower(strings.TrimSpace(f))
	if f == "" || f == "n/a" || strings.ContainsAny(f, "/\\ ") {
		return ""
	}
	return f
}

func uniquePath(dir, name string) string {
	p := filepath.Join(dir, name)
	if !fileExists(p) {
		return p
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; i < 1000; i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if !fileExists(p) {
			return p
		}
	}
	return p
}

func sameSite(host, baseHost string) bool {
	host, baseHost = strings.ToLower(host), strings.ToLower(baseHost)
	if host == baseHost {
		return true
	}
	parts := strings.Split(baseHost, ".")
	if len(parts) < 2 {
		return false
	}
	root := strings.Join(parts[len(parts)-2:], ".")
	return host == root || strings.HasSuffix(host, "."+root)
}

func (a *App) runDownload(d *DL) {
	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.dlCancel = cancel
	a.mu.Unlock()
	defer func() { cancel(); a.mu.Lock(); a.dlCancel = nil; a.mu.Unlock() }()

	finish := func(state, msg, code string) {
		if ctx.Err() != nil && state == "error" {
			state, msg = "cancelled", "Cancelled."
		}
		a.update(d, func() { d.State, d.Err, d.Code = state, msg, code })
		a.touch()
	}

	a.update(d, func() { d.State = "link" })
	a.touch()

	var format, author, dlURL string
	if d.Src != "" && d.Src != "zlib" { // Anna's Archive or a folder source
		format = usableFormat(d.Format)
		author = strings.TrimSpace(d.Author)
		if author == "Unknown author" {
			author = ""
		}
		if d.Src == "anna" {
			l, e := a.annaResolveDownload(ctx, d)
			if e != nil {
				finish("error", e.Msg, e.Code)
				return
			}
			dlURL = l
			if format == "" {
				format = usableFormat(d.Format)
			}
		} else {
			dlURL = d.URL
		}
		if format == "" {
			if u, err := url.Parse(escapeLoose(dlURL)); err == nil {
				if i := strings.LastIndex(u.Path, "."); i >= 0 {
					format = usableFormat(u.Path[i+1:])
				}
			}
		}
		if format == "" {
			format = "bin"
		}
	} else {
		// Browse rows carry no format: ask for the book details first.
		format = usableFormat(d.Format)
		author = strings.TrimSpace(d.Author)
		if format == "" || d.Hash == "" {
			res, e := a.details(ctx, d.ID, d.Hash)
			if e != nil {
				finish("error", e.Msg, e.Code)
				return
			}
			b := res["book"].(Book)
			format = usableFormat(b.Format)
			if author == "" || author == "Unknown Author" {
				author = b.Author
			}
			if d.Title == "" {
				d.Title = b.Title
			}
			if d.Hash == "" {
				d.Hash = b.Hash
			}
		}
		link, e := a.downloadLink(ctx, d.ID, d.Hash)
		if e != nil {
			finish("error", e.Msg, e.Code)
			return
		}
		dlURL = link.Link
		if !strings.HasPrefix(dlURL, "http") {
			if !strings.HasPrefix(dlURL, "/") {
				dlURL = "/" + dlURL
			}
			dlURL = a.baseURL() + dlURL
		}
		if format == "" {
			format = usableFormat(link.Ext)
		}
		if format == "" {
			format = "bin"
		}
		if author == "" {
			author = link.Author
		}
		if author == "" {
			author = "Unknown Author"
		}
	}

	eff := a.effective()
	dir := eff.DownloadDir
	if c := sanitizeName(d.Cat); c != "" {
		dir = filepath.Join(dir, c)
		if sub := sanitizeName(d.Sub); sub != "" {
			dir = filepath.Join(dir, sub)
		}
	}
	if eff.AuthorFolders {
		if af := sanitizeName(author); af != "" {
			dir = filepath.Join(dir, truncUtf8(af, 100))
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		finish("error", "Cannot create downloads directory: "+err.Error(), "")
		return
	}
	title := d.Title
	if title == "" {
		title = "Unknown Title"
	}
	base := title
	if author != "" {
		base = title + " - " + author
	}
	name := safeFilename(base, format, 240-len(".downloading"))
	target := uniquePath(dir, name)
	tmp := target + ".downloading"

	if err := a.fetchToFile(ctx, d, dlURL, tmp); err != nil {
		os.Remove(tmp)
		finish("error", err.Msg, err.Code)
		return
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		finish("error", "Failed to save downloaded file: "+err.Error(), "")
		return
	}
	a.update(d, func() { d.State, d.Path, d.Err, d.Code = "done", target, "", "" })
	a.touch()
	if d.Src == "" || d.Src == "zlib" {
		go func() { // keep the "n of N today" counter fresh
			qctx, qc := context.WithTimeout(context.Background(), 30*time.Second)
			defer qc()
			a.quota(qctx)
			a.touch()
		}()
	}
}

func (a *App) fetchToFile(ctx context.Context, d *DL, link, tmp string) *apiErr {
	base := a.baseURL()
	baseHost := ""
	if u, err := url.Parse(base); err == nil {
		baseHost = u.Hostname()
	}
	blk, _ := a.timeout("download")
	if blk < 10*time.Second {
		blk = 10 * time.Second
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var last int64 = time.Now().UnixNano()
	var stalled int32
	go func() { // stall watchdog: no byte for `blk` seconds = give up
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-cctx.Done():
				return
			case <-t.C:
				if time.Since(time.Unix(0, atomic.LoadInt64(&last))) > 2*blk {
					atomic.StoreInt32(&stalled, 1)
					cancel()
					return
				}
			}
		}
	}()

	var resp *http.Response
	cur := link
	for hop := 0; hop < 6; hop++ {
		req, err := http.NewRequestWithContext(cctx, "GET", escapeLoose(cur), nil)
		if err != nil {
			return newErr("net", err.Error())
		}
		req.Header.Set("User-Agent", a.userAgent())
		if d.Src == "anna" {
			eff := a.effective()
			if eff.AnnaUA != "" {
				req.Header.Set("User-Agent", eff.AnnaUA)
			}
			if au, err := url.Parse(a.annaBase()); err == nil && eff.AnnaCookie != "" && sameSite(req.URL.Hostname(), au.Hostname()) {
				req.Header.Set("Cookie", eff.AnnaCookie)
			}
			req.Header.Set("Referer", a.annaBase()+"/")
		}
		if d.Src == "" || d.Src == "zlib" {
			req.Header.Set("Referer", base+"/")
		}
		if ck := a.cookie(); ck != "" && d.Src == "" && sameSite(req.URL.Hostname(), baseHost) {
			req.Header.Set("Cookie", ck)
		}
		r, err := a.client().Do(req)
		if err != nil {
			if atomic.LoadInt32(&stalled) == 1 {
				return newErr("timeout", "The download stalled. Try again.")
			}
			return classify(err, false)
		}
		if isRedirect(r.StatusCode) {
			nu := resolveURL(cur, r.Header.Get("Location"))
			r.Body.Close()
			if nu == "" {
				return newErr("net", "Bad redirect from server")
			}
			cur = nu
			continue
		}
		resp = r
		break
	}
	if resp == nil {
		return newErr("net", "Too many redirects")
	}
	defer resp.Body.Close()
	ctype := strings.ToLower(resp.Header.Get("Content-Type"))
	br := bufio.NewReaderSize(resp.Body, 64<<10)
	head, _ := br.Peek(600)
	a.noteDownload(d, link, cur, resp.StatusCode, ctype, head)
	if resp.StatusCode != 200 {
		return newErr("api", fmt.Sprintf("The site answered HTTP %d for %s (details in var/last_download.txt)", resp.StatusCode, shortURL(cur)))
	}
	if d.Src == "" || d.Src == "zlib" {
		if strings.Contains(ctype, "text/html") {
			return newErr("limit", "Download limit reached or file is an HTML page")
		}
	} else if looksLikePage(head) {
		return newErr("api", "The address gave a web page instead of a file ("+shortURL(cur)+"). Details in var/last_download.txt.")
	}
	a.update(d, func() { d.State, d.Total, d.Bytes = "downloading", resp.ContentLength, 0 })
	a.touch()
	f, err := os.Create(tmp)
	if err != nil {
		return newErr("net", "Failed to open target file: "+err.Error())
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	var got int64
	pub := time.Now()
	for {
		n, rerr := br.Read(buf)
		if n > 0 {
			atomic.StoreInt64(&last, time.Now().UnixNano())
			if _, werr := f.Write(buf[:n]); werr != nil {
				return newErr("net", "Failed to write file: "+werr.Error())
			}
			got += int64(n)
			if time.Since(pub) > time.Second {
				pub = time.Now()
				a.update(d, func() { d.Bytes = got })
				a.touch()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if atomic.LoadInt32(&stalled) == 1 {
				return newErr("timeout", "The download stalled. Try again.")
			}
			return classify(rerr, false)
		}
	}
	if got == 0 {
		return newErr("net", "Download failed: the server sent an empty file")
	}
	a.update(d, func() { d.Bytes = got })
	return nil
}

// looksLikePage: the first bytes of a web page rather than a book file.
func looksLikePage(head []byte) bool {
	t := strings.ToLower(strings.TrimSpace(string(head)))
	return strings.HasPrefix(t, "<!doctype") || strings.HasPrefix(t, "<html") || strings.HasPrefix(t, "<head") ||
		strings.HasPrefix(t, "<?php") || strings.HasPrefix(t, "<body")
}

func shortURL(u string) string {
	if len(u) > 90 {
		return u[:60] + "..." + u[len(u)-25:]
	}
	return u
}

// noteDownload keeps a plain-text record of the last file request, for finding out why a source gives no file.
func (a *App) noteDownload(d *DL, asked, final string, status int, ctype string, head []byte) {
	snippet := strings.Map(func(r rune) rune {
		if r < 32 && r != '\n' {
			return ' '
		}
		return r
	}, string(head))
	txt := fmt.Sprintf("time: %s\nsource: %s\ntitle: %s\nasked: %s\nfinal: %s\nstatus: %d\ncontent-type: %s\nfirst bytes:\n%s\n",
		time.Now().Format(time.RFC3339), d.Src, d.Title, asked, final, status, ctype, snippet)
	os.WriteFile(filepath.Join(a.path("var"), "last_download.txt"), []byte(txt), 0o644)
}
