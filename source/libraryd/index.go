package main

// Indexing a folder source: the app reads the site's folders level by level (a few pages at a time, politely),
// remembers every book and author name, and then searches that index on the device. An optional AI helper
// (the reader's own Anthropic API key) can look at a sample of the site and suggest how it is laid out.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// IndexEntry kinds: "b" book folder (holds files), "f" loose file, "a" author folder, "d" folder not opened
// (past the depth limit), "c" other container folder (kept only as a path, not searchable on its own).
type IndexEntry struct {
	T string `json:"t"`           // title
	U string `json:"u"`           // page or file address
	K string `json:"k"`           // kind, see above
	F string `json:"f,omitempty"` // formats, comma separated
	A string `json:"a,omitempty"` // author (folder name at the author level)
	P string `json:"p,omitempty"` // path above it
	C int    `json:"c,omitempty"` // books under an author
	X bool   `json:"x,omitempty"` // author step done for this book
	N string `json:"n"`           // normalised text searched
}

type indexFile struct {
	Built   int64        `json:"built"`
	Pages   int          `json:"pages"`
	Partial bool         `json:"partial"`
	Entries []IndexEntry `json:"entries"`
}

type IndexStatus struct {
	ID      string `json:"id"`
	Running bool   `json:"running"`
	Pages   int    `json:"pages"`
	Entries int    `json:"entries"`
	Level   int    `json:"level"`
	Phase   string `json:"phase,omitempty"`
	Msg     string `json:"msg"`
	Err     string `json:"error,omitempty"`
	Done    bool   `json:"done"`
}

const (
	maxIndexPages   = 6000
	maxIndexEntries = 60000
)

func (a *App) indexPath(id string) string {
	return filepath.Join(a.path("var"), "index", sanitizeName(id)+".json")
}

func (a *App) loadIndex(id string) *indexFile {
	a.mu.Lock()
	if a.idxCache != nil {
		if f, ok := a.idxCache[id]; ok {
			a.mu.Unlock()
			return f
		}
	}
	a.mu.Unlock()
	var f indexFile
	if !readJSON(a.indexPath(id), &f) {
		return nil
	}
	a.mu.Lock()
	if a.idxCache == nil {
		a.idxCache = map[string]*indexFile{}
	}
	a.idxCache[id] = &f
	a.mu.Unlock()
	return &f
}

func (a *App) dropIndexCache(id string) {
	a.mu.Lock()
	delete(a.idxCache, id)
	a.mu.Unlock()
}

func (a *App) setIndexStatus(f func(s *IndexStatus)) {
	a.mu.Lock()
	f(&a.idx)
	a.mu.Unlock()
	a.touch()
}

type crawlItem struct {
	url  string
	path []string
}

// startCrawl begins reading a source in the background. Returns "" or why it could not start.
func (a *App) startCrawl(id string) string {
	src, ok := a.sourceByID(id)
	if !ok {
		return "unknown source"
	}
	a.mu.Lock()
	if a.idx.Running {
		a.mu.Unlock()
		return "an index is already being built"
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.idxCancel = cancel
	a.idx = IndexStatus{ID: id, Running: true, Msg: "Starting..."}
	a.mu.Unlock()
	a.touch()
	go func() {
		defer cancel()
		a.runCrawl(ctx, src)
	}()
	return ""
}

func (a *App) cancelCrawl() {
	a.mu.Lock()
	c := a.idxCancel
	a.mu.Unlock()
	if c != nil {
		c()
	}
}

// pageKids reads and parses one folder page (cached for probes, one retry), or says why not.
func (a *App) pageKids(ctx context.Context, src SourceDef, u string, cache map[string][]Book, cmu *sync.Mutex) ([]Book, *apiErr) {
	cmu.Lock()
	if k, ok := cache[u]; ok {
		cmu.Unlock()
		return k, nil
	}
	cmu.Unlock()
	var e *apiErr
	for try := 0; try < 2; try++ {
		var body string
		body, e = fetchPage(a, ctx, u, "crawl")
		if e == nil {
			kids := parseFolder(body, u, src)
			cmu.Lock()
			cache[u] = kids
			cmu.Unlock()
			return kids, nil
		}
		if ctx.Err() != nil || e.Code == "blocked" {
			break
		}
		time.Sleep(600 * time.Millisecond)
	}
	return nil, e
}

// childrenAreBooks looks at the first folders of a list: when they hold book files (and no folders), the whole
// list is made of book folders, so their names are the books and they need not be opened one by one.
func (a *App) childrenAreBooks(ctx context.Context, src SourceDef, folders []Book, cache map[string][]Book, cmu *sync.Mutex) bool {
	n := len(folders)
	if n > 2 {
		n = 2
	}
	sawContainer := false
	for i := 0; i < n; i++ {
		kids, e := a.pageKids(ctx, src, folders[i].URL, cache, cmu)
		if e != nil {
			continue
		}
		hasFile, hasDir := false, false
		for _, k := range kids {
			if k.Kind == "file" && !metaExts[k.Format] {
				hasFile = true
			} else if k.Kind == "folder" {
				hasDir = true
			}
		}
		if hasDir {
			sawContainer = true
		}
		if hasFile && !hasDir {
			return true
		}
	}
	return !sawContainer
}

func (a *App) runCrawl(ctx context.Context, src SourceDef) {
	src.IndexBooks, src.IndexAuthors, src.IndexOPF, src.AuthorLevel = true, true, true, 0 // book names and author names, nothing else
	const maxDepth = 6
	var (
		entries []IndexEntry
		pages   int
		failed  int
		mu      sync.Mutex
	)
	cache := map[string][]Book{}
	var cmu sync.Mutex
	level := []crawlItem{{url: src.URL}}
	visited := map[string]bool{src.URL: true}
	finishErr := ""
	a.setIndexStatus(func(s *IndexStatus) { s.Phase = "names" })
	for depth := 1; depth <= maxDepth && len(level) > 0 && ctx.Err() == nil; depth++ {
		var next []crawlItem
		sem := make(chan struct{}, 3)
		var wg sync.WaitGroup
		for _, it := range level {
			if ctx.Err() != nil || pages >= maxIndexPages || len(entries) >= maxIndexEntries {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(it crawlItem) {
				defer wg.Done()
				defer func() { <-sem }()
				kids, e := a.pageKids(ctx, src, it.url, cache, &cmu)
				cmu.Lock()
				delete(cache, it.url)
				cmu.Unlock()
				time.Sleep(100 * time.Millisecond)
				mu.Lock()
				pages++
				p := pages
				if e != nil {
					failed++
					if e.Code == "blocked" {
						finishErr = e.Msg
					}
				}
				mu.Unlock()
				if e != nil {
					return
				}
				var files, folders []Book
				for _, k := range kids {
					if k.Kind != "file" {
						folders = append(folders, k)
					} else if !metaExts[k.Format] {
						files = append(files, k)
					}
				}
				pathStr := strings.Join(it.path, " / ")
				var local []IndexEntry
				if len(files) > 0 && len(folders) == 0 && len(it.path) > 0 {
					var fm []string
					seenF := map[string]bool{}
					for _, f := range files {
						if !seenF[f.Format] {
							seenF[f.Format] = true
							fm = append(fm, f.Format)
						}
					}
					parent := ""
					if len(it.path) > 1 {
						parent = strings.Join(it.path[:len(it.path)-1], " / ")
					}
					local = append(local, IndexEntry{T: it.path[len(it.path)-1], U: it.url, K: "b", F: strings.Join(fm, ","), P: parent})
				} else {
					for _, f := range files {
						local = append(local, IndexEntry{T: f.Title, U: f.URL, K: "f", F: f.Format, P: pathStr})
					}
				}
				var nextLocal []crawlItem
				leaf := len(folders) > 0 && a.childrenAreBooks(ctx, src, folders, cache, &cmu)
				for _, d := range folders {
					np := append(append([]string{}, it.path...), d.Title)
					if !leaf && depth < maxDepth {
						nextLocal = append(nextLocal, crawlItem{url: d.URL, path: np})
					} else {
						local = append(local, IndexEntry{T: d.Title, U: d.URL, K: "d", P: pathStr})
					}
				}
				mu.Lock()
				entries = append(entries, local...)
				for _, n := range nextLocal {
					if !visited[n.url] {
						visited[n.url] = true
						next = append(next, n)
					}
				}
				n := len(entries)
				mu.Unlock()
				a.setIndexStatus(func(s *IndexStatus) {
					s.Pages, s.Entries, s.Level = p, n, depth
					s.Msg = fmt.Sprintf("Book names: %d pages read, %d books found", p, n)
				})
			}(it)
		}
		wg.Wait()
		level = next
	}
	cancelled := ctx.Err() != nil
	partial := cancelled || pages >= maxIndexPages || len(entries) >= maxIndexEntries
	a.saveIndexFile(src, entries, pages, partial) // the names are kept even if the author step is stopped
	if !cancelled && len(entries) > 0 {
		entries = a.readAuthors(ctx, src, entries, pages)
		cancelled = ctx.Err() != nil
	}
	a.setIndexStatus(func(s *IndexStatus) {
		s.Running, s.Done, s.Phase = false, true, ""
		s.Pages, s.Entries = pages, len(entries)
		note := ""
		if failed > 0 {
			note = fmt.Sprintf(" (%d pages could not be read; Update the index to try them again.)", failed)
		}
		switch {
		case cancelled:
			s.Msg = "Stopped. What was found so far is kept; Update the index to continue." + note
		case len(entries) == 0 && finishErr != "":
			s.Err = finishErr
		case len(entries) == 0:
			s.Err = "Nothing was found. Check the address, or open the source once to see that it lists folders."
		case partial:
			s.Msg = fmt.Sprintf("Done (partial: limit reached). %d items.", len(entries)) + note
		default:
			s.Msg = fmt.Sprintf("Done. %d items from %d pages.", len(entries), pages) + note
		}
	})
}

// splitAuthors turns "A، B" (or "A, B") into its names.
func splitAuthors(s string) []string {
	s = strings.ReplaceAll(s, "،", ",")
	s = strings.ReplaceAll(s, ";", ",")
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// finalizeEntries drops old author entries, rebuilds them from the authors of the books (with a count),
// and sets the searchable text of every entry.
func finalizeEntries(entries []IndexEntry, src SourceDef) []IndexEntry {
	var books []IndexEntry
	counts := map[string]int{}
	var order []string
	for _, e := range entries {
		if e.K == "a" {
			continue
		}
		for _, n := range splitAuthors(e.A) {
			if counts[n] == 0 {
				order = append(order, n)
			}
			counts[n]++
		}
		books = append(books, e)
	}
	if src.IndexAuthors || src.IndexOPF {
		sort.Strings(order)
		for _, n := range order {
			books = append(books, IndexEntry{T: n, K: "a", C: counts[n]})
		}
	}
	for i := range books {
		books[i].N = normSearch(books[i].T + " " + books[i].A + " " + books[i].P)
	}
	return books
}

func (a *App) saveIndexFile(src SourceDef, entries []IndexEntry, pages int, partial bool) []IndexEntry {
	if len(entries) == 0 {
		return entries
	}
	entries = finalizeEntries(entries, src)
	out := indexFile{Built: time.Now().Unix(), Pages: pages, Partial: partial, Entries: entries}
	if b, err := json.Marshal(out); err == nil {
		os.MkdirAll(filepath.Dir(a.indexPath(src.ID)), 0o755)
		writeFileAtomic(a.indexPath(src.ID), b)
	}
	a.dropIndexCache(src.ID)
	a.mu.Lock()
	for i := range a.set.Sources {
		if a.set.Sources[i].ID == src.ID {
			a.set.Sources[i].IndexedAt = out.Built
			a.set.Sources[i].IndexCount = len(entries)
		}
	}
	a.mu.Unlock()
	a.saveSettings()
	return entries
}

var reOpfCreator = regexp.MustCompile(`(?is)<(?:dc:)?creator\b[^>]*>(.*?)</(?:dc:)?creator>`)

// opfAuthors reads the authors out of a book's .opf metadata file.
func opfAuthors(opf string) string {
	var names []string
	seen := map[string]bool{}
	for _, m := range reOpfCreator.FindAllStringSubmatch(opf, -1) {
		inner := strings.ReplaceAll(strings.ReplaceAll(m[1], "<![CDATA[", ""), "]]>", "")
		if n := textOf(inner); n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return strings.Join(names, "، ")
}

// readAuthors opens each book folder, notes its formats, and reads the author from its .opf file.
// It only does books not done before, and keeps the index saved as it goes, so it can be stopped and resumed.
func (a *App) readAuthors(ctx context.Context, src SourceDef, entries []IndexEntry, pages int) []IndexEntry {
	var idxs []int
	for i, e := range entries {
		if (e.K == "b" || e.K == "d") && !e.X {
			idxs = append(idxs, i)
		}
	}
	total := len(idxs)
	var mu sync.Mutex
	done, sinceSave, withOpf := 0, 0, 0
	var noOpf bool
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	a.setIndexStatus(func(s *IndexStatus) { s.Phase = "authors"; s.Msg = fmt.Sprintf("Authors: 0 of %d books", total) })
	for _, i := range idxs {
		mu.Lock()
		stop := noOpf
		mu.Unlock()
		if ctx.Err() != nil || stop {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			mu.Lock()
			u := entries[i].U
			mu.Unlock()
			body, e := fetchPage(a, ctx, u, "crawl")
			time.Sleep(100 * time.Millisecond)
			if e != nil {
				return // a failed page is tried again next time
			}
			var fm []string
			seenF := map[string]bool{}
			opf := ""
			for _, k := range parseFolder(body, u, src) {
				if k.Kind != "file" {
					continue
				}
				if metaExts[k.Format] {
					if opf == "" {
						opf = k.URL
					}
				} else if !seenF[k.Format] {
					seenF[k.Format] = true
					fm = append(fm, k.Format)
				}
			}
			author := ""
			if opf != "" {
				if ob, e2 := fetchPage(a, ctx, opf, "crawl"); e2 == nil {
					author = opfAuthors(ob)
				} else if ctx.Err() != nil {
					return
				}
			}
			mu.Lock()
			if len(fm) > 0 {
				entries[i].K, entries[i].F = "b", strings.Join(fm, ",")
			}
			if author != "" {
				entries[i].A = author
			}
			if opf != "" {
				withOpf++
			}
			entries[i].X = true
			done++
			if done == 20 && withOpf == 0 { // twenty books and not one author file: this site has none
				noOpf = true
			}
			sinceSave++
			d, save := done, sinceSave >= 150
			if save {
				sinceSave = 0
			}
			mu.Unlock()
			a.setIndexStatus(func(s *IndexStatus) {
				s.Msg = fmt.Sprintf("Authors: %d of %d books", d, total)
				s.Entries = len(entries)
			})
			if save {
				mu.Lock()
				snap := append([]IndexEntry{}, entries...)
				mu.Unlock()
				a.saveIndexFile(src, snap, pages, true)
			}
		}(i)
	}
	wg.Wait()
	return a.saveIndexFile(src, entries, pages, ctx.Err() != nil)
}

// startAuthors continues the author step on an existing index.
func (a *App) startAuthors(id string) string {
	src, ok := a.sourceByID(id)
	if !ok {
		return "unknown source"
	}
	idx := a.loadIndex(id)
	if idx == nil {
		return "Build the book index first."
	}
	a.mu.Lock()
	if a.idx.Running {
		a.mu.Unlock()
		return "an index is already being built"
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.idxCancel = cancel
	a.idx = IndexStatus{ID: id, Running: true, Phase: "authors", Msg: "Starting..."}
	a.mu.Unlock()
	a.touch()
	entries := append([]IndexEntry{}, idx.Entries...)
	pages := idx.Pages
	src.IndexOPF = true
	go func() {
		defer cancel()
		entries = a.readAuthors(ctx, src, entries, pages)
		a.setIndexStatus(func(s *IndexStatus) {
			s.Running, s.Done, s.Phase = false, true, ""
			s.Entries = len(entries)
			if ctx.Err() != nil {
				s.Msg = "Stopped. Start again to continue where it stopped."
			} else {
				s.Msg = fmt.Sprintf("Done. %d items.", len(entries))
			}
		})
	}()
	return ""
}

func authorFor(src SourceDef, path []string) string {
	if src.AuthorLevel > 0 && len(path) > src.AuthorLevel {
		return path[src.AuthorLevel-1]
	}
	return ""
}

// ------------------------------------------------------------------ searching the index

func (a *App) indexSearch(src SourceDef, q, author, mode string, page int) (R, *apiErr) {
	idx := a.loadIndex(src.ID)
	if idx == nil {
		return nil, newErr("noindex", "This source has not been indexed yet. Build its index to search all of it.")
	}
	toks := strings.Fields(normSearch(q))
	an := normSearch(author)
	var hits []Book
	for _, e := range idx.Entries {
		if mode == "authors" {
			if e.K != "a" {
				continue
			}
		} else if e.K == "a" || e.K == "c" {
			continue
		}
		if an != "" {
			match := false
			for _, n := range splitAuthors(e.A) {
				if normSearch(n) == an {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		ok := true
		for _, t := range toks {
			if !strings.Contains(e.N, t) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		b := Book{ID: e.U, Title: e.T, Author: e.A, Format: e.F, URL: e.U, Src: src.ID, Count: e.C}
		switch e.K {
		case "f":
			b.Kind = "file"
			if i := strings.Index(e.F, ","); i >= 0 {
				b.Format = e.F[:i]
			}
		case "a":
			b.Kind, b.CType = "folder", "author"
			b.Author = ""
		default:
			b.Kind = "folder"
		}
		hits = append(hits, b)
	}
	sort.SliceStable(hits, func(i, j int) bool { return normSearch(hits[i].Title) < normSearch(hits[j].Title) })
	const per = 60
	start := (page - 1) * per
	if start > len(hits) {
		start = len(hits)
	}
	end := start + per
	more := end < len(hits)
	if end > len(hits) {
		end = len(hits)
	}
	return R{"books": hits[start:end], "has_more": more, "page": page, "total": len(hits), "indexed": len(idx.Entries),
		"built": idx.Built, "partial": idx.Partial}, nil
}

// ------------------------------------------------------------------ structure analysis (+ optional AI)

type levelStat struct {
	Level     int `json:"level"`
	Pages     int `json:"pages"`
	Folders   int `json:"folders"`
	Files     int `json:"files"`
	BookDirs  int `json:"book_dirs"`
	Container int `json:"containers"`
	Opf       int `json:"opf"`
}

type suggestion struct {
	AuthorLevel  int    `json:"author_level"`
	MaxDepth     int    `json:"max_depth"`
	IndexBooks   bool   `json:"index_books"`
	IndexAuthors bool   `json:"index_authors"`
	IndexOPF     bool   `json:"index_opf"`
	Notes        string `json:"notes"`
}

// sampleStructure reads a handful of pages per level (at most 30) to see how the site is laid out.
func (a *App) sampleStructure(ctx context.Context, src SourceDef) ([]levelStat, map[int][]string, *apiErr) {
	stats := []levelStat{}
	samples := map[int][]string{}
	level := []crawlItem{{url: src.URL}}
	for depth := 1; depth <= 4 && len(level) > 0 && ctx.Err() == nil; depth++ {
		st := levelStat{Level: depth}
		var next []crawlItem
		take := level
		if len(take) > 6 {
			take = take[:6]
		}
		for _, it := range take {
			body, e := fetchPage(a, ctx, it.url, "crawl")
			if e != nil {
				if depth == 1 {
					return nil, nil, e
				}
				continue
			}
			a.setProg(fmt.Sprintf("Looking at level %d...", depth))
			st.Pages++
			kids := parseFolder(body, it.url, src)
			nf, nd := 0, 0
			for _, k := range kids {
				if k.Kind == "file" && k.Format == "opf" {
					st.Opf++
				}
				if k.Kind == "file" {
					nf++
				} else {
					nd++
					if len(samples[depth]) < 25 {
						samples[depth] = append(samples[depth], k.Title)
					}
					if len(next) < 40 {
						next = append(next, crawlItem{url: k.URL, path: append(append([]string{}, it.path...), k.Title)})
					}
				}
			}
			st.Folders += nd
			st.Files += nf
			if nf > 0 && nd == 0 {
				st.BookDirs++
			} else if nd > 0 {
				st.Container++
			}
			time.Sleep(100 * time.Millisecond)
		}
		stats = append(stats, st)
		// next level: spread the sample over different parents
		level = nil
		step := 1
		if len(next) > 6 {
			step = len(next) / 6
		}
		for i := 0; i < len(next); i += step {
			level = append(level, next[i])
		}
	}
	return stats, samples, nil
}

func heuristicSuggestion(stats []levelStat) suggestion {
	sg := suggestion{MaxDepth: 2, IndexBooks: true, Notes: "Guessed from the shape of the folders."}
	deepest := 0 // first level whose pages hold book files
	for _, st := range stats {
		if st.Files > 0 {
			deepest = st.Level
			break
		}
	}
	if deepest >= 3 {
		sg.MaxDepth = deepest - 1 // book names come from the listing one level above the files: fast
	}
	// A level with many folders, with the books still two levels further down, is an author level.
	for k := 1; k <= len(stats); k++ {
		if stats[k-1].Folders >= 30 && deepest >= k+2 {
			sg.AuthorLevel, sg.IndexAuthors = k, true
			sg.Notes = fmt.Sprintf("Level %d looks like authors (many folders, each holding books).", k)
			break
		}
	}
	if sg.MaxDepth < sg.AuthorLevel+1 {
		sg.MaxDepth = sg.AuthorLevel + 1
	}
	sg.MaxDepth = clamp(sg.MaxDepth, 1, 5)
	for _, st := range stats {
		if st.Opf > 0 { // book folders carry .opf metadata files: they hold the author
			sg.IndexOPF, sg.IndexAuthors = true, true
			sg.Notes += " Book folders have .opf metadata files, so authors can be read from them."
			break
		}
	}
	return sg
}

const aiPromptHead = `You help a small e-reader app index a website that lists book folders and files as links.
Given the statistics and sample folder names below, answer with ONLY a JSON object, no other text:
{"author_level": <0-4>, "max_depth": <1-5>, "index_books": true, "index_authors": <true|false>, "notes": "<one short sentence>"}
- max_depth: how many folder levels must be read to reach the books (book folders hold the files).
- author_level: the folder level (1 = first level under the start page) whose folder names are AUTHORS, or 0 if the site has no author level.
- Collection/category folders (a handful of big folders) are not authors.
`

func (a *App) aiSuggest(ctx context.Context, src SourceDef, stats []levelStat, samples map[int][]string) (suggestion, *apiErr) {
	var sb strings.Builder
	sb.WriteString(aiPromptHead)
	sb.WriteString("\nSite: " + src.Name + " (" + src.URL + ")\nLevel statistics (pages looked at, folders, files, book folders, container folders):\n")
	for _, s := range stats {
		sb.WriteString(fmt.Sprintf("level %d: pages=%d folders=%d files=%d bookfolders=%d containers=%d\n", s.Level, s.Pages, s.Folders, s.Files, s.BookDirs, s.Container))
	}
	for lv := 1; lv <= 4; lv++ {
		if len(samples[lv]) > 0 {
			sb.WriteString(fmt.Sprintf("sample folder names at level %d: %s\n", lv, strings.Join(samples[lv], " | ")))
		}
	}
	text, e := a.aiComplete(ctx, sb.String())
	if e != nil {
		return suggestion{}, e
	}
	i, j := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if i < 0 || j < i {
		return suggestion{}, newErr("api", "The AI answer had no suggestion in it.")
	}
	var sg suggestion
	if err := json.Unmarshal([]byte(text[i:j+1]), &sg); err != nil {
		return suggestion{}, newErr("api", "The AI answer could not be read.")
	}
	sg.AuthorLevel = clamp(sg.AuthorLevel, 0, 4)
	sg.MaxDepth = clamp(sg.MaxDepth, 1, 5)
	sg.IndexBooks = true
	if sg.AuthorLevel > 0 {
		sg.IndexAuthors = true
	}
	return sg, nil
}

// analyze looks at the site, gets a suggestion (AI when a key is set, otherwise a rule of thumb), and
// optionally applies it and starts the crawl.
func (a *App) analyze(ctx context.Context, id string, useAI, apply, start bool) R {
	src, ok := a.sourceByID(id)
	if !ok {
		return fail(newErr("api", "Unknown source."))
	}
	a.setProg("Looking at the site...")
	stats, samples, e := a.sampleStructure(ctx, src)
	if e != nil {
		return fail(e)
	}
	sg := heuristicSuggestion(stats)
	res := R{"ok": true, "stats": stats, "used_ai": false}
	if _, _, k := a.aiCreds(); useAI && k != "" {
		a.setProg("Asking the AI helper...")
		if ai, e2 := a.aiSuggest(ctx, src, stats, samples); e2 == nil {
			sg = ai
			res["used_ai"] = true
		} else {
			res["ai_error"] = e2.Msg
		}
	}
	res["suggestion"] = sg
	if apply {
		a.mu.Lock()
		for i := range a.set.Sources {
			if a.set.Sources[i].ID == id {
				x := &a.set.Sources[i]
				x.IndexBooks, x.IndexAuthors, x.IndexDepth, x.AuthorLevel, x.IndexOPF = sg.IndexBooks, sg.IndexAuthors, sg.MaxDepth, sg.AuthorLevel, sg.IndexOPF || x.IndexOPF
				x.Configured = true
				x.Notes = sg.Notes
			}
		}
		a.mu.Unlock()
		a.saveSettings()
		if start {
			if why := a.startCrawl(id); why != "" {
				res["start_error"] = why
			} else {
				res["started"] = true
			}
		}
	}
	return res
}
