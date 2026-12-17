# Library for Kindle (KUAL)

Search, browse and download books on a Kindle from **Z-Library**, **Anna's Archive** and **any website you add**
(for example `http://www.islamport.com/kindle/`). No KOReader needed. A background daemon (`libraryd`, Go) plus a
touch-friendly page opened from KUAL or the Home screen.

Z-Library is a port of the KOReader plugin zlibrary.koplugin 1.0.65: login, server auto-discovery, search with languages /
formats / order, recommended, most popular, My books (favorites, downloaded, booklists), book details, similar books,
comments, download categories, timeouts, and the rest of its settings.

## New in 0.3.4
* **Anna's Archive**: server list with a check of which mirrors answer (and which show a browser check), your own address,
  sign-in with the **secret key** or **e-mail and password** (forms are read from the site's own account page), **browser
  cookies** for Google sign-in or a browser check (paste them, or put `anna_cookie.txt` in `/mnt/us/library/var/` and tap
  "Load from file"), a member key for fast downloads, and a download routine that follows the site's own download links
  with your cookies. If a page cannot be read, the page is saved as `var/last_anna_*.html` so it can be inspected.
* **Indexing** for every added source (Settings > Sources > tap a source, or the Index button in the folder view): choose
  whether to index **book titles** and/or **authors**, how many folder levels to read, and which level holds the authors.
  Then search the **whole source** (Search: whole source), browse **Authors**, and open a book folder. Indexing runs in
  the background and can be stopped; the index is kept in `/mnt/us/library/var/index/`.
* **AI helper (optional, free options)**: pick Google Gemini, Groq, OpenRouter (free models), Mistral or Cerebras (free tiers;
  limits change) or Anthropic Claude (paid), give your own key by typing it or by loading `var/ai_key.txt`, tap Test, and
  "Analyze with AI and build" and automatic indexing of new sources use it to suggest the depth and author level. Only folder
  counts and a few folder names are sent, and only when a key is saved. Without a key a simple built-in guess is used.
* **Scrolling**: every page and settings screen that is longer than the screen now has Up / Down buttons (and swipes or
  page-turn buttons scroll it), so nothing is cut off.
* **Z-Library book page**: description shown on the page, and a Details table with every field the site gives
  (publisher, edition, series, volume, pages, language, format, size, rating, quality, ISBN, categories, dates);
  empty "0" values are hidden.

## Repository layout

```
extensions/library/        the KUAL extension (copy this folder to /mnt/us/extensions/)
  menu.json config.xml manifest.json pkg.env
  bin/                     KUAL actions (install, launch, restart, stop, uninstall, status)
  common/pkg-lib.sh        install / launch machinery
  library/                 payload installed to /mnt/us/library: sbin/libraryd (built), scripts, cacert.pem
  waf/                     the page: index.html, app.js, style.css, catalog.js, fonts
  scriptlets/library.sh    Home-screen launcher (name "Library", with icon)
koreader/library.koplugin/   the KOReader plugin (copy to koreader/plugins/); tests in koreader/tests/
source/libraryd/           daemon source (Go, standard library only)
source/librarybuild.sh     builds the ARM daemon and the KUAL zip
.github/workflows/         builds everything on GitHub
```

Everything is named **library** (folder `/mnt/us/library`, daemon `libraryd`, app id `dev.library.app`).

## Build

* **On GitHub (nothing to install):** push this repository. The *build-library-kual* workflow runs `go vet`, builds the
  ARM daemon and uploads **library-kual.zip** (Actions → the run → Artifacts). Push a tag such as `v0.3.4` and the zip is
  attached to a GitHub Release instead.
* **On a PC with Go 1.21+:** `sh source/librarybuild.sh` → writes `extensions/library/library/sbin/libraryd` and, if `zip`
  is installed, `library-kual.zip`.

## Install on the Kindle

1. Unzip `library-kual.zip` into `/mnt/us/extensions/` (so `/mnt/us/extensions/library/menu.json` exists).
2. KUAL → **Library** → *Setup and maintenance* → **Install / update Library** (once, and again after each update).
3. KUAL → **Library** → **Open Library**. Z-Library: Settings → Account → *Set credentials*.

**Coming from the old "Z-Library" 0.1.x build?** Installing Library copies its settings (account, session) from
`/mnt/us/zlibrary`. Afterwards, in the old menu run *Remove Home-screen launcher* and *Uninstall*, then delete
`/mnt/us/extensions/zlibrary`, and add the new launcher (*Add Home-screen launcher*).

## Using it

* **Library home:** one tile per source. Settings → *Open at start* skips the picker; KUAL → Library → *Choose a source* always shows it.
* **Z-Library:** Search, Recommended, Most popular, My books (Favorites / Downloaded / Booklists), server link, account.
* **Anna's Archive:** Search and Featured. Address default `https://annas-archive.is` (changeable). The annas-archive.is site's
  book pages currently lead every download button to a login page, so files only download if a page exposes a direct link
  or you enter an official member key (Settings → Anna's Archive). The app tells you when that is the case.
* **Your own sources:** Settings → Sources → *Add a source* (preset button for islamport.com/kindle). Any page that lists
  folders and book files as links works: browse folders, filter by name (Arabic spelling variants match), open a file, download.
* **Downloads:** queue with progress, cancel, daily Z-Library quota, files already on the Kindle with delete.
  Default folder `/mnt/us/documents/Library`; categories and author folders are in Settings → Downloads.

## Notes

* Port **8744** (Daily Reads uses 8742, Daily News 8743), so all three can be installed together. "Arabic Kindle Books" (islamport.com/kindle) is added as a source on first install.
* Optional `/mnt/us/library/var/library_credentials.json` with any of `{"baseUrl","email","password","userId","userKey"}` overrides the Z-Library settings.
* The password is stored in plain text in `/mnt/us/library/var/settings.json` (like the KOReader plugin); a pasted session avoids that.
* Blocked server: Z-Library link → Auto-discover; the *User agent* in Advanced can be changed.
* Logs: `/mnt/us/library/var/libraryd.log`, `launch_log.txt`; page-turn key codes: `var/keys.log`.
* Z-Library uses an unofficial API and websites change; when a source stops working that is usually why. Please respect copyright law.

## Status

The daemon code was written without a Go compiler available. Version 0.1.0 of the Z-Library-only build compiled and ran on
a Kindle; 0.3.4 adds `sources.go` and edits to `app.go` and `download.go`, so the first GitHub build is its first compile.
If `go vet` reports an error, send it and it gets fixed.
