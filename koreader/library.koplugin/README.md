# Library for KOReader (library.koplugin)

The same Library as the Kindle KUAL app, as a KOReader plugin: **Z-Library** (the complete zlibrary.koplugin 1.0.65 code is
built in, renamed so it can be installed next to the original), **Anna's Archive**, and **any folder-style website you add**
(for example `http://www.islamport.com/kindle/`), with an index for searching those websites by book or author name.

## Install
1. Copy the folder `library.koplugin` into KOReader's `plugins/` folder and restart KOReader.
2. Main menu (search tab) > **Library**. Z-Library: Library > Z-Library > Settings > sign in, exactly as in the original.

Settings are kept in KOReader's own settings (`library.lua`, separate from the original plugin's). Indexes, cookies files and the
last-download note live in `koreader/library_data/`.

## What it does
* **Library > Z-Library** shows the original plugin's whole menu (search, recommended, popular, My books, settings...).
* **Anna's Archive**: search, featured, book details, download. Server address and a **Check all servers** test, sign in with the
  **secret key** or **e-mail and password** (the forms are read from the site's own account page), **Browser cookies** (paste them,
  or copy `anna_cookie.txt` to `koreader/library_data/`: first line the cookie, optional line `User-Agent: ...`) for Google
  sign-in or a browser check, a member key for fast downloads, and a download routine that follows the site's own download links.
* **Your own sources**: add a name and an address. Browse folders, filter by name (Arabic spellings match), open a file, download it
  with the Z-Library plugin's download folder, categories and "open now" prompt.
* **Index (islamport style, as in the Arabic Library plugin)**: book names come from each library's listing; authors and formats
  are read from each book folder and its `.opf` metadata file. Stop and continue any time ("Read authors (continue)"). Options:
  index book titles, index authors, read authors from `.opf`, folder levels, author level. Then **Search the whole source**
  finds a book by its name or its author's name, and **Authors** lists them.
* **AI helper (optional)**: Google Gemini, Groq, OpenRouter (free models), Mistral, Cerebras (free tiers; limits change) or Anthropic
  Claude (paid). Type the key, or copy `ai_key.txt` to `koreader/library_data/` (first line the key; optional `provider=` and
  `model=` lines). "Analyze with AI and build" and automatic indexing of new sources send only folder counts and a few folder
  names. Without a key a simple built-in guess is used.

## 0.3.4
The index follows the whole site by itself and keeps only book names and author names (authors from each book's .opf file).
Anna's Archive keeps the server you chose (switching by itself is an option), and the Formats filter works for Anna's Archive and
folder sources.

## 0.3.2
Indexing is one button (Library > source > Index options > Build the index); a new site is looked at once by a built-in rule and
islamport comes ready. The AI helper is no longer shown. Anna's Archive falls back to other servers by itself and the real error is
shown on a failed search.

## Status
Written without KOReader at hand. The parts that do not need KOReader (page and form parsing, the index crawl, author reading,
search, AI request shapes) have unit tests, and the whole screen flow was run against stand-ins for KOReader's widgets
(`tests/run.lua`, `tests/ui_smoke.lua`, run with any Lua). It has not been run inside KOReader yet, so expect small fixes:
please send `koreader/crash.log` if a menu does nothing.

Sites change without notice; when a source stops working that is usually why. Please respect copyright law.
