# Library — KUAL extension (standalone, no KOReader)

Books on a jailbroken Kindle (kindlehf, firmware 5.16.x), built from the same KUAL package as Daily Reads / Daily News:
a small background daemon (`libraryd`) plus a WAF front-end that opens from KUAL or the Home screen.

Three kinds of source, chosen on the **Library** home screen:

- **Z-Library** - a port of the KOReader plugin zlibrary.koplugin 1.0.65: login, server auto-discovery, search
  (languages, formats, order, books/articles), Recommended, Most popular, My books (Favorites / Downloaded / Booklists),
  book page (download, favorite, similar books, description, comments), download categories, timeouts.
- **Anna's Archive** - search, Featured, book pages. Address defaults to `https://annas-archive.is` (changeable).
  That site's book pages currently send every download button to a login page, so a file only downloads if the page
  shows a direct link or you enter an official member key (Settings -> Anna's Archive). The app says when that is the case.
- **Your own sources** - any web page that lists folders and book files as links. **Arabic Kindle Books**
  (`http://www.islamport.com/kindle/`) is added on first install; add more in Settings -> Sources. Browse folders,
  filter by name (Arabic spelling variants match), open a file, download it.

What is different from Daily Reads / Daily News:

- Separate install folder (`/mnt/us/library`), app id `dev.library.app` and port **8744**, so it sits next to Daily Reads
  (8742) and Daily News (8743).
- The build script is `source/librarybuild.sh`, so it does not clash with another app's build script.
- Newspaper icon replaced by a book icon named "Library".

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

## Install

1. Unzip at the Kindle USB root so you get `/mnt/us/extensions/library/menu.json`.
2. KUAL -> **Library** -> **Setup and maintenance** -> **Install / update Library** (once, and after every update).
3. KUAL -> **Library** -> **Open Library**. For Z-Library: Settings -> Account -> *Set credentials*.

Settings, sessions and sources live in `/mnt/us/library/` and survive an upgrade (`var`, `data`). Coming from the old
"zlibrary" 0.1.x build: Install copies its settings from `/mnt/us/zlibrary`; afterwards use the old menu's
*Remove Home-screen launcher* and *Uninstall*, delete `/mnt/us/extensions/zlibrary`, then *Add Home-screen launcher* here.

## Using it

- **Library home**: a tile per source, Add a source, Downloads, Settings, About. Settings -> *Open at start* opens one
  source directly; KUAL -> Library -> *Choose a source* always shows the picker. KUAL also has shortcuts straight to
  Z-Library Search / Recommended / Most popular / My books and Anna's Archive Search / Featured.
- **Downloads**: queue with progress and cancel, daily Z-Library quota, files in the download folder (delete).
  Default folder `/mnt/us/documents/Library`; categories and author folders in Settings -> Downloads.
- **Settings**: Sources, Open at start, Z-Library account and server, Anna's Archive address and key, Downloads, View
  (covers, items per page, text size), Search options, Timeouts, Advanced (clear credentials/session/caches, logging,
  user agent).

## Notes

- Optional `/mnt/us/library/var/library_credentials.json` with any of `{"baseUrl","email","password","userId","userKey"}`
  overrides the Z-Library settings. The password is stored in plain text in `var/settings.json` (like the KOReader
  plugin); a pasted session (userid + userkey) avoids that.
- Z-Library uses an unofficial API and websites change; when a source stops working that is usually why.
  Please respect copyright law.
- Troubleshooting: `/mnt/us/library/var/libraryd.log`, `start_log.txt`, `launch_log.txt`, `keys.log`.

## Building the daemon

`libraryd` is Go (standard library only, Go >= 1.21). `sh source/librarybuild.sh` builds it straight into
`extensions/library/library/sbin/libraryd` and, if `zip` is available, makes `library-kual.zip`. A GitHub Actions
workflow (in the GitHub source package) does the same without installing anything.

Version 0.3.4. The 0.3.4 sources (`sources.go`, edits to `app.go`, `download.go`) have not been compiled by the author of
this package; the first build is their first compile.
