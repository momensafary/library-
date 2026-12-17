/* Z-Library WAF - ES5 for Mesquite (old WebKit). Talks to libraryd over image beacons + JSON files. */
var APP_ID = "dev.library.app";
var WAF_VERSION = "0.3.4";
var BASE = "http://127.0.0.1:8744";
var FONT_SCALE = [0.8, 0.9, 1.0, 1.15, 1.3, 1.5, 1.75];
var LANG_PAGE = 8;

var S = {
    settings: { font_size: 3, search_per_page: 6, browse_per_page: 6, languages: [], extensions: [], categories: [], timeouts: {} },
    status: null,
    view: "home", stack: [],
    L: null,              // list context
    B: null,              // book context
    T: null,              // text context (description / comments)
    ov: null, ovStack: [],
    rid: 0, wait: null, beacon: 0,
    openTs: -1, navSeq: -1,
    rpage: 0, rpages: 1, rh: 100,
    src: null, coverQ: [], dlBook: null, settingsLoaded: false, toast: "", localFiles: null, localDir: "", lastDlSig: ""
};

var SEARCH_TABS = [["search", "Search"], ["popular", "Most popular"], ["recommended", "Recommended"]];
var BOOK_TABS = [["favorites", "Favorites"], ["downloaded", "Downloaded"], ["booklists", "Booklists"]];
var TAB_OP = { popular: "popular", recommended: "recommended", favorites: "favorites", downloaded: "downloaded", booklists: "booklists", booklist: "booklist", search: "search" };

/* ------------------------------------------------------------------ transport */

function cmd(op, params) {
    var q = "op=" + encodeURIComponent(op), k;
    if (params) {
        for (k in params) {
            if (params.hasOwnProperty(k)) { q += "&" + k + "=" + encodeURIComponent(params[k]); }
        }
    }
    S.beacon++;
    var img = new Image();
    img.src = BASE + "/cmd?" + q + "&n=" + new Date().getTime() + "_" + S.beacon;
    return true;
}

function xhrGet(url, cb) {
    var xhr = new XMLHttpRequest();
    try { xhr.open("GET", url, true); } catch (e) { cb(e); return; }
    xhr.onreadystatechange = function () {
        if (xhr.readyState !== 4) { return; }
        if ((xhr.status === 0 || xhr.status === 200) && xhr.responseText) { cb(null, xhr.responseText); }
        else { cb("HTTP " + xhr.status); }
    };
    try { xhr.send(null); } catch (e2) { cb(e2); }
}

function getJSON(path, cb) {
    var t = "?t=" + new Date().getTime();
    function parse(err, text) {
        if (err) { return false; }
        var v;
        try { v = JSON.parse(text); } catch (e) { return false; }
        cb(null, v);
        return true;
    }
    xhrGet("data/" + path + t, function (err, text) {
        if (parse(err, text)) { return; }
        xhrGet(BASE + "/data/" + path + t, function (err2, text2) {
            if (!parse(err2, text2)) { cb(err2 || "bad json"); }
        });
    });
}

function tapOn(el, fn) {
    if (!el) { return; }
    var locked = false;
    el.addEventListener("mousedown", function (ev) {
        if (locked) { return; }
        locked = true;
        if (ev && ev.preventDefault) { ev.preventDefault(); }
        setTimeout(function () { locked = false; }, 350);
        fn(ev);
    });
}

function tapDelegate(el, fn) {
    var locked = false;
    el.addEventListener("mousedown", function (ev) {
        var n = ev.target || ev.srcElement;
        while (n && n !== el) {
            if (n.getAttribute && n.getAttribute("data-act")) { break; }
            n = n.parentNode;
        }
        if (!n || n === el) { return; }
        var tag = n.tagName ? String(n.tagName).toLowerCase() : "";
        if (n.disabled || locked) { return; }
        locked = true;
        setTimeout(function () { locked = false; }, 350);
        if (tag !== "input" && tag !== "textarea" && ev.preventDefault) { ev.preventDefault(); }
        fn(n.getAttribute("data-act"), n);
    });
}

/* A request that produces a result: send, then poll res.json until it carries our rid. */
function request(op, params, cb) {
    var p = params || {}, rid = "r" + (++S.rid) + "_" + new Date().getTime();
    p.rid = rid;
    if (p.src === undefined && srcParam()) { p.src = srcParam(); }
    S.wait = { rid: rid, cb: cb, op: op, t0: new Date().getTime(), tries: 0 };
    setBusy(true);
    cmd(op, p);
    setTimeout(pollRes, 450);
}

function pollRes() {
    var w = S.wait;
    if (!w) { return; }
    getJSON("res.json", function (err, v) {
        if (S.wait !== w) { return; }
        if (!err && v && v.rid === w.rid) {
            S.wait = null;
            setBusy(false);
            if (v.cancelled) { return; }
            w.cb(v);
            return;
        }
        if (new Date().getTime() - w.t0 > 45000) {
            S.wait = null;
            setBusy(false);
            showError(S.versionBad ? "No answer: the background program is older than this page (see the red note above)." : "No answer from the background program. KUAL > Library > Setup and maintenance > Restart daemon.");
            return;
        }
        setTimeout(pollRes, 600);
    });
}

function setBusy(on) {
    var b = byId("busy");
    if (!on) { b.style.display = "none"; return; }
    var st = S.status, msg = (st && st.busy_msg) || "Working...";
    if (st && st.prog) { msg += " " + st.prog; }
    b.innerHTML = esc(msg) + ' <span class="mini">(tap to cancel)</span>';
    b.style.display = "block";
}

function versionMsg() {
    var d = S.status && S.status.version;
    return "The background program on the Kindle (libraryd " + (d || "an old version") + ") is older than this page (" + WAF_VERSION + "), so the new buttons cannot work. Build the new libraryd (README: \"Getting the background program\"), copy it to extensions/library/library/sbin/, then run KUAL > Library > Setup and maintenance > Install / update Library.";
}

function showVersionBanner() {
    showError(versionMsg());
}

function showError(t) { setError(t ? esc(t) : ""); }

/* ------------------------------------------------------------------ helpers */

function setting(k) { return S.settings[k]; }
function inList(arr, v) { var i; for (i = 0; i < (arr || []).length; i++) { if (arr[i] === v) { return i; } } return -1; }
function fmtBytes(n) {
    if (!n || n < 0) { return "0 B"; }
    if (n < 1024) { return n + " B"; }
    if (n < 1048576) { return (n / 1024).toFixed(0) + " KB"; }
    return (n / 1048576).toFixed(1) + " MB";
}
function getDl(id) {
    var d = (S.status && S.status.downloads) || [], i, hit = null;
    for (i = 0; i < d.length; i++) { if (d[i].id === id) { hit = d[i]; } }
    return hit;
}
function isRTL(s) { return /[\u0590-\u08FF]/.test(s || ""); }
function perPage() { return S.L && S.L.group === "search" ? (setting("search_per_page") || 6) : (setting("browse_per_page") || 6); }
function coversOn() { return S.L && S.L.group === "search" ? setting("cover_search") : setting("cover_browse"); }

/* ------------------------------------------------------------------ navigation */



function goBack() {
    if (S.ov) { return; }
    if (S.view === "text") { showText(false); }
    var prev = S.stack.pop();
    if (!prev) { S.view = "home"; S.src = null; render(); return; }
    S.view = prev.view; S.L = prev.L; S.B = prev.B;
    if (S.view === "home") { S.src = null; }
    render();
}

function goHome() {
    if (S.ov) { closeOverlay(); }
    showText(false);
    S.stack = []; S.view = "home"; S.src = null; S.L = null; render();
}

function showText(on) {
    byId("view-text").style.display = on ? "" : "none";
    byId("screen").style.display = on ? "none" : "";
    byId("pager").style.display = on ? "none" : "";
    byId("tabs").style.display = on ? "none" : "";
}


/* ------------------------------------------------------------------ home */

function accountLine() {
    var st = S.status;
    if (!st) { return "Starting..."; }
    var s = "Server: " + esc(st.base || "?") + "<br>";
    if (st.logged_in) {
        s += "Signed in" + (st.email ? " as " + esc(st.email) : "") + ".";
        if (st.quota_limit >= 0) { s += " Downloads today: " + st.quota_today + " / " + st.quota_limit + "."; }
    } else { s += "Not signed in - open Settings &gt; Account."; }
    return s;
}




/* ------------------------------------------------------------------ lists */









function listPage(d) {
    var L = S.L, pp = perPage();
    if (!L || L.tab === "booklists") { return; }
    if (d < 0) { if (L.page > 0) { L.page--; renderListScreen(); } return; }
    if ((L.page + 1) * pp < L.books.length) { L.page++; renderListScreen(); return; }
    if (L.has_more) { loadList(L, L.apiPage + 1, true); }
}



/* ------------------------------------------------------------------ book */





function bookAct(act) {
    var B = S.B, b = B.book;
    if (act === "b-download") {
        var bb = {}, k2;
        for (k2 in B.stub) { if (B.stub.hasOwnProperty(k2)) { bb[k2] = B.stub[k2]; } }
        for (k2 in b) { if (b.hasOwnProperty(k2) && b[k2] !== "" && b[k2] !== undefined) { bb[k2] = b[k2]; } }
        beginDownload(bb);
    }
    else if (act === "b-dlcancel") { cmd("dl_cancel", { id: b.id }); setTimeout(pollStatus, 600); }
    else if (act === "b-refresh" && srcKind() === "folder") { renderBook(); }
    else if (act === "b-fav") {
        request(B.fav ? "fav_del" : "fav_add", { id: b.id }, function (v) {
            if (!v.ok) { failDialog(v, null); return; }
            B.fav = !!v.fav; renderBook();
        });
    }
    else if (act === "b-similar") {
        var L = newList("search");
        L.tab = "similar"; L.q = "";
        request("similar", { id: b.id, hash: b.hash || B.stub.hash }, function (v) {
            if (!v.ok) { failDialog(v, null); return; }
            L.tab = "search"; L.loaded = true; L.books = v.books || []; L.q = "";
            L.noSearchBox = true;
            S.stack.push({ view: "book", L: S.L, B: B });
            S.L = L; S.view = "search"; render();
            byId("title").innerHTML = "Similar books";
        });
    }
    else if (act === "b-desc") {
        showTextScreen("Description", b.description ? "<div>" + (srcKind() === "zlib" ? b.description : esc(b.description)) + "</div>" : "<div>No description available</div>");
    }
    else if (act === "b-comments") {
        request("comments", { id: b.id }, function (v) {
            if (!v.ok) { failDialog(v, null); return; }
            var c = v.comments || [], i, s = "";
            if (!c.length) { s = "<div>No comments to display</div>"; }
            for (i = 0; i < c.length; i++) {
                s += '<div class="cm" style="margin-left:' + (c[i].depth * 1.2) + 'em"><b>' + esc(c[i].name) + (c[i].premium ? " \u2605" : "") + '</b><span class="d">' + esc(c[i].date) + '</span><div>' + esc(c[i].text) + '</div></div>';
            }
            showTextScreen("Comments", s);
        });
    }
    else if (act === "b-refresh") { B.full = false; fetchBook(); }
    else if (act === "b-undl") {
        request("dl_del", { id: b.id }, function (v) {
            if (!v.ok) { failDialog(v, null); return; }
            showError("");
            goBack();
            if (S.L && S.L.tab === "downloaded") { S.L.books = removeById(S.L.books, b.id); renderListScreen(); }
        });
    }
}

function removeById(arr, id) { var o = [], i; for (i = 0; i < arr.length; i++) { if (arr[i].id !== id) { o.push(arr[i]); } } return o; }

/* ------------------------------------------------------------------ text pages (description / comments) */

function baseFontPx() {
    var px = 16;
    try { px = parseFloat(window.getComputedStyle(document.body, null).fontSize) || 16; } catch (e) {}
    return px;
}

function showTextScreen(title, html) {
    S.stack.push({ view: S.view, L: S.L, B: S.B });
    S.view = "text";
    S.T = { title: title, html: html };
    render();
}

function renderText() {
    showText(true);
    byId("text-title").innerHTML = esc(S.T.title);
    byId("read-body").innerHTML = S.T.html;
    byId("read-body").className = "read-body" + (isRTL(S.T.html.replace(/<[^>]*>/g, "")) ? " read-rtl" : "");
    S.rpage = 0;
    layoutText(false);
}

function layoutText(keep) {
    var lvl = setting("font_size") || 3, px = Math.round(baseFontPx() * FONT_SCALE[lvl - 1]), lh = Math.round(px * 1.55);
    var body = byId("read-body"), rv = byId("read-view");
    body.style.fontSize = px + "px"; body.style.lineHeight = "1.55";
    var avail = vpH() - rv.offsetTop - 90;
    var h = Math.max(lh * 4, Math.floor(avail / lh) * lh);
    rv.style.height = h + "px";
    S.rh = h;
    var total = body.offsetHeight || body.scrollHeight || h, ratio = keep ? S.rpage / Math.max(1, S.rpages) : 0;
    S.rpages = Math.max(1, Math.ceil(total / h));
    S.rpage = keep ? Math.min(S.rpages - 1, Math.floor(ratio * S.rpages + 0.0001)) : 0;
    textPageShow();
}

function textPageShow() {
    byId("read-view").scrollTop = S.rpage * S.rh;
    byId("read-pos").innerHTML = (S.rpage + 1) + " / " + S.rpages;
    byId("btn-prev-page").disabled = S.rpage <= 0;
    byId("btn-next-page").disabled = S.rpage >= S.rpages - 1;
}

function textPage(d) {
    var np = S.rpage + d;
    if (np < 0 || np >= S.rpages) { return; }
    S.rpage = np; textPageShow();
}

function changeFont(d) {
    var v = (setting("font_size") || 3) + d;
    if (v < 1 || v > FONT_SCALE.length) { return; }
    S.settings.font_size = v;
    cmd("set", { key: "font_size", value: v });
    layoutText(true);
}

/* ===== multi-source core ===== */
var BUILTIN = [
    { id: "zlib", name: "Z-Library", mono: "Z", kind: "zlib" },
    { id: "anna", name: "Anna's Archive", mono: "A", kind: "anna" }
];
var AI_PROVIDERS = [
    { id: "gemini", name: "Google Gemini", free: true, models: ["gemini-2.0-flash", "gemini-2.5-flash", "gemini-1.5-flash"], where: "aistudio.google.com (Get API key)" },
    { id: "groq", name: "Groq", free: true, models: ["llama-3.3-70b-versatile", "llama-3.1-8b-instant"], where: "console.groq.com (API keys)" },
    { id: "openrouter", name: "OpenRouter (free models)", free: true, models: ["meta-llama/llama-3.3-70b-instruct:free", "google/gemini-2.0-flash-exp:free", "deepseek/deepseek-chat-v3-0324:free"], where: "openrouter.ai (Keys); use models ending in :free" },
    { id: "mistral", name: "Mistral", free: true, models: ["mistral-small-latest", "open-mistral-nemo"], where: "console.mistral.ai (API keys)" },
    { id: "cerebras", name: "Cerebras", free: true, models: ["llama3.1-8b", "llama-3.3-70b"], where: "cloud.cerebras.ai (API keys)" },
    { id: "anthropic", name: "Anthropic Claude (paid)", free: false, models: ["claude-sonnet-5-5", "claude-haiku-5-5"], where: "console.anthropic.com (API keys)" }
];
function aiProv() {
    var id = setting("ai_provider") || "gemini", i;
    for (i = 0; i < AI_PROVIDERS.length; i++) { if (AI_PROVIDERS[i].id === id) { return AI_PROVIDERS[i]; } }
    return AI_PROVIDERS[0];
}
var ANNA_TABS = [["search", "Search"], ["popular", "Featured"]];

function allSources() {
    var l = BUILTIN.slice(0), c = setting("sources") || [], i;
    for (i = 0; i < c.length; i++) {
        l.push({ id: c[i].id, name: c[i].name, mono: (c[i].name || "?").charAt(0).toUpperCase(), kind: "folder", url: c[i].url });
    }
    return l;
}
function srcDef(id) {
    var l = allSources(), i;
    for (i = 0; i < l.length; i++) { if (l[i].id === id) { return l[i]; } }
    return null;
}
function srcKind() { var d = srcDef(S.src); return d ? d.kind : "zlib"; }
function srcName() { var d = srcDef(S.src); return d ? d.name : "Library"; }
function srcParam() { return (S.src && S.src !== "zlib") ? S.src : ""; }
function hostOf(u) { var m = /^https?:\/\/([^\/]+)/i.exec(u || ""); return m ? m[1] : (u || ""); }
function chip(t) { return t ? '<span class="chip">' + esc(String(t).toUpperCase()) + '</span>' : ''; }
function isListView(v) {
    return v === "search" || v === "popular" || v === "recommended" || v === "favorites" || v === "downloaded" || v === "booklists" || v === "booklist" || v === "folder";
}
function lastSeg(s) { var p = (s || "").split("/"); return p[p.length - 1] || ""; }

function viewTitle() {
    var v = S.view;
    if (v === "home") { return "Library"; }
    if (v === "srchome") { return srcName(); }
    if (v === "downloads") { return "Downloads"; }
    if (v === "text") { return S.T ? S.T.title : ""; }
    if (v === "book") { return srcName(); }
    if (v === "folder") { return S.L && S.L.crumb ? lastSeg(S.L.crumb) : srcName(); }
    if (v === "booklist" && S.L && S.L.booklist) { return S.L.booklist.name; }
    if (S.L && S.L.noSearchBox) { return "Similar books"; }
    if (v === "popular") { return srcKind() === "anna" ? "Featured" : "Most popular"; }
    if (v === "recommended") { return "Recommended"; }
    if (v === "favorites" || v === "downloaded" || v === "booklists") { return "My books"; }
    return "Search";
}

function openSource(id) {
    var d = srcDef(id);
    if (!d) { S.view = "home"; render(); return; }
    S.stack = [{ view: "home", L: null, B: null }];
    S.src = id; S.L = null; S.B = null;
    if (d.kind === "folder") {
        S.view = "folder";
        S.L = newList("folder");
        S.L.folderURL = d.url;
        render();
        loadList(S.L, 1, false);
    } else {
        S.view = "srchome";
        render();
    }
}


function renderHome() {
    var l = allSources(), i, h = '<div class="hero"><div class="hero-t">Library</div><div class="hero-s">Choose where to look for books</div></div>';
    for (i = 0; i < l.length; i++) {
        h += '<div class="tile" data-act="src:' + esc(l[i].id) + '"><span class="mono' + (l[i].kind === "folder" ? " mono-f" : "") + '">' +
            (l[i].kind === "folder" ? '<span class="ic">&#xF07B;</span>' : esc(l[i].mono)) + '</span>' +
            '<span class="tile-go ic">&#xF054;</span><div class="tile-t">' + esc(l[i].name) + '</div><div class="tile-s">' + esc(srcSub(l[i])) + '</div></div>';
    }
    h += '<div class="tile tile-add" data-act="m-addsrc"><span class="mono mono-add">+</span><div class="tile-t">Add a source</div><div class="tile-s">A website with folders of books, like islamport.com/kindle</div></div>';
    h += '<div class="strip"><button type="button" data-act="m-downloads"><span class="ic">&#xF019;</span> Downloads</button>' +
        '<button type="button" data-act="m-settings"><span class="ic">&#xF013;</span> Settings</button>' +
        '<button type="button" data-act="m-about"><span class="ic">&#xF05A;</span> About</button></div>';
    byId("screen").innerHTML = h;
}

function mrow(act, ic, label, sub) {
    return '<div class="mrow" data-act="' + act + '"><span class="mrow-ic ic">' + ic + '</span><span class="mrow-go ic">&#xF054;</span>' +
        '<div class="mrow-t">' + label + '</div>' + (sub ? '<div class="mrow-s">' + sub + '</div>' : '') + '</div>';
}

function renderSrcHome() {
    var d = srcDef(S.src) || BUILTIN[0], h = '<div class="hero hero-src"><span class="mono">' + esc(d.mono) + '</span><div class="hero-t">' + esc(d.name) + '</div><div class="hero-s">' + esc(srcSub(d)) + '</div></div>';
    h += mrow("m-search", "&#xF002;", "Search", "Find a book by title, author or ISBN");
    if (d.kind === "zlib") {
        h += mrow("m-recommended", "&#xF005;", "Recommended", "Picked for your account");
        h += mrow("m-popular", "&#xF091;", "Most popular", "What readers are downloading");
        h += mrow("m-mybooks", "&#xF02D;", "My books", "Favorites, downloaded, booklists");
        h += mrow("m-link", "&#xF0C1;", "Server and account", esc((S.status && S.status.base) || ""));
    } else if (d.kind === "anna") {
        h += mrow("m-popular", "&#xF005;", "Featured", "Records shown on the front page");
        h += mrow("m-annaset", "&#xF013;", "Site address and member key", esc(setting("anna_base") || "https://annas-archive.is"));
    }
    byId("screen").innerHTML = h;
}

function homeAct(act) {
    if (act.indexOf("src:") === 0) { openSource(act.substring(4)); }
    else if (act === "m-addsrc") { openOverlay({ kind: "addsource", title: "Add a source" }); }
    else if (act === "m-downloads") { openDownloads(); }
    else if (act === "m-settings") { openOverlay({ kind: "settings", title: "Settings" }); }
    else if (act === "m-about") { openOverlay({ kind: "about", title: "About" }); }
}

function srcHomeAct(act) {
    if (act === "m-search") { openTab("search"); }
    else if (act === "m-recommended") { openTab("recommended"); }
    else if (act === "m-popular") { openTab("popular"); }
    else if (act === "m-mybooks") { openTab("favorites"); }
    else if (act === "m-link") { openOverlay({ kind: "link", title: "Z-Library link" }); }
    else if (act === "m-annaset") { openOverlay({ kind: "anna", title: "Anna's Archive" }); }
}

function render() {
    if (!S.versionBad) { showError(""); }
    if (!S.wait) { setBusy(false); }
    var v = S.view;
    showText(v === "text");
    if (isListView(v)) { renderTabs(); renderListScreen(); }
    else {
        byId("tabs").innerHTML = "";
        byId("pager").innerHTML = "";
        if (v === "home") { renderHome(); }
        else if (v === "srchome") { renderSrcHome(); }
        else if (v === "book") { renderBook(); }
        else if (v === "downloads") { renderDownloads(); }
        else if (v === "text") { renderText(); }
    }
    byId("title").innerHTML = esc(viewTitle());
    byId("btn-back").style.visibility = v === "home" ? "hidden" : "visible";
    byId("btn-home").style.visibility = v === "home" ? "hidden" : "visible";
}

/* ===== lists ===== */
function newList(tab) {
    var group = (tab === "favorites" || tab === "downloaded" || tab === "booklists" || tab === "booklist") ? "mybooks" : (tab === "folder" ? "folder" : "search");
    return { tab: tab, group: group, books: [], page: 0, apiPage: 0, has_more: false, total: 0, q: "", loaded: false,
        ctype: setting("content_type") || "book", lists: [], booklist: null, note: "", folderURL: "", crumb: "" };
}

function openTab(tab) {
    var keep = S.L && S.L.tab === tab ? S.L : null;
    var L = keep || newList(tab);
    S.L = L;
    if (S.view !== tab) { S.stack.push({ view: S.view, L: null, B: S.B }); }
    S.view = tab;
    render();
    if (!L.loaded && tab !== "search") { loadList(L, 1, false); }
}

function switchTab(tab) {
    if (S.L && S.L.tab === tab) { return; }
    var fresh = newList(tab);
    S.L = fresh;
    S.view = tab;
    render();
    if (tab !== "search") { loadList(fresh, 1, false); }
}

function renderTabs() {
    var L = S.L, group, h = "", i, cur;
    if (!L || L.noSearchBox || L.group === "folder") { byId("tabs").innerHTML = ""; return; }
    group = srcKind() === "anna" ? ANNA_TABS : (L.group === "mybooks" ? BOOK_TABS : SEARCH_TABS);
    cur = L.tab === "booklist" ? "booklists" : L.tab;
    for (i = 0; i < group.length; i++) {
        h += '<button type="button" data-act="tab:' + group[i][0] + '"' + (group[i][0] === cur ? ' class="on"' : '') + '>' + group[i][1] + '</button>';
    }
    byId("tabs").innerHTML = '<div class="seg">' + h + '</div>';
}


function renderListScreen() {
    var L = S.L, h = "", i, pp, start, end, rows, b, more, pages;
    if (!L) { return; }
    if (L.tab === "search" && !L.noSearchBox) {
        h += '<div class="searchbox"><input type="text" id="q" value="' + esc(L.q) + '" placeholder="Title, author or ISBN"><button type="button" class="go" data-act="do-search"><span class="ic">&#xF002;</span></button></div>';
        h += '<div class="opts">';
        if (srcKind() === "zlib") { h += '<button type="button" data-act="ctype">' + (L.ctype === "article" ? "Articles" : "Books") + '</button><button type="button" data-act="pick-langs">Languages \u00B7 ' + (S.settings.languages || []).length + '</button>'; }
        h += '<button type="button" data-act="pick-exts">Formats \u00B7 ' + (S.settings.extensions || []).length + '</button><button type="button" data-act="pick-order">Order</button></div>';
    }
    if (L.tab === "folder") {
        h += '<div class="searchbox"><input type="text" id="q" value="' + esc(L.q) + '" placeholder="' + (L.scope === "all" ? "Search the whole source" : "Filter this folder by name") + '"><button type="button" class="go" data-act="do-filter"><span class="ic">&#xF002;</span></button></div>';
        h += '<div class="opts"><button type="button" data-act="scope">Search: ' + (L.scope === "all" ? "whole source" : "this folder") + '</button><button type="button" data-act="pick-exts">Formats \u00B7 ' + (S.settings.extensions || []).length + '</button><button type="button" data-act="f-authors">Authors</button><button type="button" data-act="f-index">Index</button></div>';
        h += '<div class="crumb" dir="auto">' + esc(srcName()) + (L.author ? ' \u203A ' + esc(L.author) : '') + (L.crumb ? ' \u203A ' + esc(L.crumb.split("/").join(" \u203A ")) : '') + '</div>' +
            (L.loaded ? '<div class="crumb">' + L.total + ' items</div>' : '') + '<div class="crumb" id="idx-line">' + idxLineText() + '</div>';
    }
    if (L.note) { h += '<div class="hint">' + esc(L.note) + '</div>'; }
    if (L.tab === "booklists") {
        rows = L.lists;
        if (!L.loaded) { h += '<div class="empty">Loading...</div>'; }
        else if (!rows.length) { h += '<div class="empty">You have no booklists.</div>'; }
        for (i = 0; i < rows.length; i++) {
            h += '<div class="row" data-act="open-list" data-i="' + i + '"><span class="go ic">&#xF054;</span><div class="row-text"><div class="row-title">' + esc(rows[i].name) +
                '</div><div class="row-meta">' + (rows[i].count || 0) + ' books</div></div></div>';
        }
        byId("screen").innerHTML = h;
        byId("pager").innerHTML = "";
        return;
    }
    pp = perPage();
    start = L.page * pp;
    end = Math.min(L.books.length, start + pp);
    if (L.tab === "search" && !L.loaded && !L.books.length && !L.noSearchBox) { h += renderHistory(); }
    else if (!L.books.length) { h += '<div class="empty">' + (L.loaded ? "Nothing found here." : "Loading...") + '</div>'; }
    for (i = start; i < end; i++) { b = L.books[i]; h += b.kind === "folder" ? folderRow(b, i) : bookRow(b, i); }
    byId("screen").innerHTML = h;
    more = (end < L.books.length) || L.has_more;
    pages = Math.max(1, Math.ceil(L.books.length / pp)) + (L.has_more ? "+" : "");
    byId("pager").innerHTML = L.books.length ?
        '<button type="button" data-act="lprev"' + (L.page <= 0 ? ' disabled' : '') + '><span class="ic">&#xF053;</span></button><span class="pg">' +
        (L.page + 1) + ' / ' + pages + '</span><button type="button" data-act="lnext"' + (more ? '' : ' disabled') + '><span class="ic">&#xF054;</span></button>' : "";
}

function renderHistory() {
    var h = setting("history") || [], i, s = "";
    if (!h.length) { return '<div class="empty">Type a title, author or ISBN, then tap the search button.</div>'; }
    s += '<div class="section-title">Recent searches</div>';
    for (i = 0; i < h.length; i++) {
        s += '<div class="hist" data-act="hist" data-i="' + i + '"><span class="x ic" data-act="hist-del" data-i="' + i + '">&#xF00D;</span><span class="ic hi">&#xF017;</span> ' + esc(h[i]) + '</div>';
    }
    s += '<button type="button" class="ghost" data-act="hist-clear">Clear history</button>';
    return s;
}



function doSearch() {
    var L = S.L, el = byId("q");
    if (!L || L.tab !== "search") { return; }
    var q = el ? el.value.replace(/^\s+|\s+$/g, "") : L.q;
    if (!q) { showError("Type something to search for."); return; }
    L.q = q; L.books = []; L.page = 0; L.loaded = false; L.has_more = false; L.total = 0;
    if (el && el.blur) { el.blur(); }
    request("search", { q: q, page: 1, ctype: L.ctype }, function (v) {
        if (S.L !== L) { return; }
        if (!v.ok) { renderListScreen(); failDialog(v, doSearch); return; }
        L.loaded = true; L.apiPage = 1; L.books = v.books || []; L.has_more = !!v.has_more; L.total = v.total || 0;
        renderListScreen();
        loadSettingsFile();
    });
}


function openFolder(b) {
    var nl = newList("folder");
    nl.folderURL = b.url;
    S.stack.push({ view: "folder", L: S.L, B: S.B });
    S.L = nl; S.view = "folder";
    render();
    loadList(nl, 1, false);
}

function listAct(act, n) {
    var i = parseInt(n.getAttribute("data-i"), 10), L = S.L;
    if (act.indexOf("tab:") === 0) { switchTab(act.substring(4)); }
    else if (act === "do-search") { doSearch(); }
    else if (act === "do-filter") { doFilter(); }
    else if (act === "ctype") {
        L.ctype = L.ctype === "article" ? "book" : "article";
        cmd("set", { key: "content_type", value: L.ctype });
        S.settings.content_type = L.ctype;
        renderListScreen();
    }
    else if (act === "pick-langs") { openOverlay({ kind: "langs", title: "Search languages", page: 0 }); }
    else if (act === "pick-exts") { openOverlay({ kind: "exts", title: "Search formats" }); }
    else if (act === "pick-order") { openOverlay({ kind: "order", title: "Search order" }); }
    else if (act === "hist") { var h = setting("history") || []; if (h[i]) { L.q = h[i]; doSearch(); } }
    else if (act === "hist-del") { var hh = setting("history") || []; cmd("history_del", { q: hh[i] }); hh.splice(i, 1); renderListScreen(); }
    else if (act === "hist-clear") { cmd("history_clear"); S.settings.history = []; renderListScreen(); }
    else if (act === "lprev") { listPage(-1); }
    else if (act === "lnext") { listPage(1); }
    else if (act === "open-list") {
        var nl = newList("booklist");
        nl.booklist = L.lists[i];
        S.stack.push({ view: "booklists", L: L, B: S.B });
        S.L = nl; S.view = "booklist"; render();
        loadList(nl, 1, false);
    }
    else if (act === "open-folder") { openFolder(L.books[i]); }
    else if (act === "open-author") { openAuthor(L.books[i]); }
    else if (act === "scope") { L.scope = L.scope === "all" ? "here" : "all"; renderListScreen(); }
    else if (act === "f-authors") { showAuthors(); }
    else if (act === "f-index") { openOverlay({ kind: "srcset", title: "Index of " + srcName(), id: S.src }); }
    else if (act === "f-stop") { cmd("index_cancel"); setTimeout(pollStatus, 700); }
    else if (act === "open-book") { openBook(L.books[i]); }
}

/* ===== book page ===== */
function openBook(stub) {
    if (!stub) { return; }
    S.stack.push({ view: S.view, L: S.L, B: S.B });
    var lite = srcKind() === "folder";
    S.B = { stub: stub, book: stub, fav: null, full: lite };
    S.view = "book";
    render();
    if (!lite) { fetchBook(); }
}

function fetchBook() {
    var B = S.B;
    request("details", { id: B.stub.id, hash: B.stub.hash || "" }, function (v) {
        if (S.B !== B) { return; }
        if (!v.ok) { failDialog(v, fetchBook); return; }
        B.book = v.book; B.full = true; B.fav = (v.fav === undefined ? null : v.fav);
        if (!B.book.format && B.stub.format) { B.book.format = B.stub.format; }
        renderBook();
    });
}



function decodeURIComponentSafe(s) { try { return decodeURIComponent(s); } catch (e) { return s; } }

function startDownload(cat, sub) {
    var b = S.dlBook || S.B.book, st = S.B ? S.B.stub : {};
    cmd("download", { id: b.id, hash: b.hash || st.hash || "", title: b.title, author: b.author || "", format: b.format || st.format || "",
        cat: cat || "", sub: sub || "", src: srcParam(), u: b.url || "" });
    setTimeout(pollStatus, 800);
}

function beginDownload(book) {
    S.dlBook = book;
    if (setting("ask_category") && (setting("categories") || []).length) { openOverlay({ kind: "catpick", title: "File into category" }); }
    else { startDownload("", ""); }
}


/* ===== scrolling: pages that are taller than the screen are shown a screenful at a time ===== */
/* Covers arrive in the background: the placeholder shows at once and the picture replaces it when it is there. */
function coverHtml(b, phClass) {
    var ph = '<span class="' + phClass + '">&#xF02D;</span>';
    if (!b.cover_file) { return ph; }
    return ph + '<img style="display:none" src="data/' + esc(b.cover_file) + '" onload="coverOk(this)" onerror="coverFail(this)">';
}
function coverOk(img) { img.style.display = "block"; if (img.previousSibling && img.previousSibling.style) { img.previousSibling.style.display = "none"; } }
function coverFail(img) {
    var i, base = (img.getAttribute("src") || "").replace(/\?r=\d+$/, "");
    for (i = 0; i < S.coverQ.length; i++) { if (S.coverQ[i].img === img) { return; } }
    S.coverQ.push({ img: img, base: base, tries: 0 });
}
function coverRetry() {
    var q = S.coverQ, keep = [], i, c;
    for (i = 0; i < q.length; i++) {
        c = q[i];
        if (!c.img.parentNode || (c.img.complete && c.img.naturalWidth > 0) || c.tries >= 12) { continue; }
        c.tries++;
        c.img.src = c.base + "?r=" + c.tries;
        keep.push(c);
    }
    S.coverQ = keep;
}

function bottomMargin() { var v = parseInt(S.settings.bottom_margin, 10); return v > 0 ? v : 140; }
function nz(v) { v = (v === undefined || v === null) ? "" : String(v); return (v === "0" || v === "0.0" || v === "0.00") ? "" : v; }
function vpH() { return window.LIB_VPH || window.innerHeight || 1000; }
function offsetTopOf(el) { var t = 0; while (el) { t += el.offsetTop || 0; el = el.offsetParent; } return t; }

function scrollBarHtml(cur, total) {
    return '<button type="button" data-act="sc:up"' + (cur <= 0 ? ' disabled' : '') + '><span class="ic">&#xF077;</span> Up</button><span class="pg">' + (cur + 1) + ' / ' + total +
        '</span><button type="button" data-act="sc:down"' + (cur >= total - 1 ? ' disabled' : '') + '>Down <span class="ic">&#xF078;</span></button>';
}

function fitScreen() {
    var sc = byId("screen"), bar = byId("scrollbar"), avail, top, step;
    S.sc = null; bar.innerHTML = "";
    if (S.view === "text") { return; }
    sc.style.height = "auto"; sc.scrollTop = 0;
    top = offsetTopOf(sc);
    avail = vpH() - top - byId("pager").offsetHeight - bottomMargin();
    if (avail > 160 && sc.scrollHeight > avail + 8) {
        step = avail - 30;
        sc.style.height = avail + "px";
        S.sc = { cur: 0, total: Math.ceil((sc.scrollHeight - 30) / step), step: step };
        bar.innerHTML = scrollBarHtml(0, S.sc.total);
    } else { sc.style.height = "auto"; }
}

function scheduleFit() { setTimeout(fitScreen, 30); }

function scrollMove(d) {
    var q = S.ov ? S.ovsc : S.sc;
    if (!q) { return false; }
    var n = q.cur + d;
    if (n < 0 || n >= q.total) { return false; }
    q.cur = n;
    if (S.ov) { byId("overlay-body").scrollTop = n * q.step; byId("ov-scrollbar").innerHTML = scrollBarHtml(n, q.total); }
    else { byId("screen").scrollTop = n * q.step; byId("scrollbar").innerHTML = scrollBarHtml(n, q.total); }
    return true;
}

function fitOverlay() {
    var body = byId("overlay-body"), bar = byId("ov-scrollbar"), avail, step;
    S.ovsc = null; bar.innerHTML = "";
    body.style.height = "auto"; body.scrollTop = 0;
    avail = vpH() - offsetTopOf(body) - (bottomMargin() - 20);
    if (avail > 160 && body.scrollHeight > avail + 8) {
        step = avail - 30;
        body.style.height = avail + "px";
        S.ovsc = { cur: 0, total: Math.ceil((body.scrollHeight - 30) / step), step: step };
        bar.innerHTML = scrollBarHtml(0, S.ovsc.total);
    }
}

/* ===== book page: everything the site tells us ===== */
function stripHtml(t) {
    t = String(t || "").replace(/<\s*br\s*\/?>/gi, "\n").replace(/<\/(p|div|li|h[1-6])>/gi, "\n").replace(/<[^>]*>/g, "");
    return t.replace(/&nbsp;/g, " ").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&").replace(/\n{3,}/g, "\n\n").replace(/^\s+|\s+$/g, "");
}

function frow(label, val) { val = nz(val); return val ? '<tr><td class="fk">' + esc(label) + '</td><td class="fv">' + esc(val) + '</td></tr>' : ''; }

function renderBook() {
    var B = S.B, b, h, dl, fmt, label, from, kind = srcKind(), coverBox, desc, shown;
    if (!B) { return; }
    b = B.book;
    fmt = (b.format || B.stub.format || "").toUpperCase();
    coverBox = '<div class="bk-cover">' + coverHtml(b, "ph") + '</div>';
    h = '<div class="bk-head">' + coverBox +
        '<div class="bk-title"' + (isRTL(b.title) ? ' style="direction:rtl"' : '') + '>' + esc(b.title) + '</div>' +
        (b.author && b.author !== "Unknown author" ? '<div class="bk-author">' + esc(b.author) + '</div>' : '') +
        '<div class="bk-chips">' + chipList(fmt) + (b.size ? '<span class="chip chip-o">' + esc(b.size) + '</span>' : '') + (b.lang ? '<span class="chip chip-o">' + esc(b.lang) + '</span>' : '') + (nz(b.year) ? '<span class="chip chip-o">' + esc(nz(b.year)) + '</span>' : '') + '</div></div>';
    dl = getDl(b.id);
    if (dl && (dl.state === "queued" || dl.state === "link" || dl.state === "downloading")) {
        label = dl.state === "downloading" ? "Downloading " + fmtBytes(dl.bytes) + (dl.total > 0 ? " of " + fmtBytes(dl.total) : "") : "Preparing the download...";
        h += '<button type="button" class="primary busy" data-act="b-dlcancel">' + label + '<span class="sub">tap to cancel</span></button>';
    } else if (dl && dl.state === "done") {
        h += '<div class="okbox"><span class="ic">&#xF00C;</span> Saved to ' + esc(dl.path) + '</div>';
    } else {
        h += '<button type="button" class="primary" data-act="b-download"><span class="ic">&#xF019;</span> ' + (fmt && fmt.indexOf(",") < 0 ? "Download " + fmt : "Download") + '</button>';
        if (dl && dl.state === "error") { h += '<div class="errbox">' + esc(dl.error || "Download failed") + '</div>'; }
    }
    if (kind === "anna" && B.full && !setting("has_anna_cookie") && !setting("has_anna_key")) {
        h += '<div class="hint">Anna\'s Archive usually needs you to be signed in before it hands out files. Settings > Anna\'s Archive.</div>';
    }
    h += '<div class="btn-grid">';
    if (kind === "zlib") {
        if (B.fav !== null) { h += '<button type="button" data-act="b-fav"><span class="ic">' + (B.fav ? "&#xF004;" : "&#xF08A;") + '</span> ' + (B.fav ? "Unfavorite" : "Favorite") + '</button>'; }
        h += '<button type="button" data-act="b-similar"><span class="ic">&#xF002;</span> Similar</button>';
        h += '<button type="button" data-act="b-comments"><span class="ic">&#xF0E5;</span> Comments</button>';
        h += '<button type="button" data-act="b-refresh"><span class="ic">&#xF021;</span> Refresh</button>';
        from = S.stack.length ? S.stack[S.stack.length - 1] : null;
        if (from && from.L && from.L.tab === "downloaded") { h += '<button type="button" data-act="b-undl"><span class="ic">&#xF1F8;</span> Remove</button>'; }
    } else if (kind === "anna") {
        h += '<button type="button" data-act="b-refresh"><span class="ic">&#xF021;</span> Refresh</button>';
    }
    h += '</div>';
    desc = stripHtml(b.description);
    if (desc) {
        shown = desc.length > 650 ? desc.substring(0, 650).replace(/\s+\S*$/, "") + "\u2026" : desc;
        h += '<div class="section-title">About this book</div><div class="desc"' + (isRTL(desc) ? ' style="direction:rtl;text-align:right"' : '') + '>' + esc(shown).replace(/\n/g, "<br>") + '</div>';
        if (desc.length > 650) { h += '<button type="button" class="ghost" data-act="b-desc">Read the full description</button>'; }
    } else if (B.full && kind !== "folder") { h += '<div class="hint">The site gives no description for this book.</div>'; }
    h += '<div class="section-title">Details</div><table class="facts">' + frow("Author", b.author && b.author !== "Unknown author" ? b.author : "") + frow("Year", b.year) + frow("Publisher", b.publisher) +
        frow("Edition", b.edition) + frow("Series", b.series) + frow("Volume", b.volume) + frow("Pages", b.pages) + frow("Language", b.lang) + frow("Format", fmt) + frow("Size", b.size) +
        frow("Rating", b.rating) + frow("Quality", b.quality) + frow("ISBN / ID", b.identifier) + frow("Categories", b.categories) + frow("Added", b.date_added) +
        frow("Downloaded", b.date_download) + frow("Saved", b.date_saved) + (kind === "folder" ? frow("Folder", b.author) + frow("File", b.url ? decodeURIComponentSafe(b.url) : "") : "") + frow("Source", srcName()) + '</table>';
    byId("screen").innerHTML = h;
}

function chipList(f) {
    var p = String(f || "").split(","), i, o = "";
    for (i = 0; i < p.length; i++) { if (p[i]) { o += chip(p[i]); } }
    return o;
}

function srcSub(d) {
    var st = S.status || {}, idx = st.index || {};
    if (d.kind === "zlib") {
        if (!st.logged_in) { return "Not signed in"; }
        return "Signed in" + (st.quota_limit >= 0 ? " \u00B7 " + st.quota_today + " of " + st.quota_limit + " downloads today" : "");
    }
    if (d.kind === "anna") { return setting("has_anna_cookie") ? "Signed in with saved cookies" : "Search the open catalog"; }
    var cfg = folderCfg(d.id);
    if (idx.running && idx.id === d.id) { return "Indexing: " + idx.entries + " items so far"; }
    return hostOf(d.url) + (cfg && cfg.index_count ? " \u00B7 " + cfg.index_count + " items indexed" : " \u00B7 not indexed");
}

function folderCfg(id) {
    var c = setting("sources") || [], i;
    for (i = 0; i < c.length; i++) { if (c[i].id === id) { return c[i]; } }
    return null;
}

function folderRow(b, i) {
    var rtl = isRTL(b.title), author = b.ctype === "author", meta = "";
    if (author) { meta = chip("author") + (b.count ? esc(b.count + " books") : ""); }
    else { meta = chipList(b.format) + (b.author ? esc(b.author) : ""); }
    return '<div class="row frow' + (rtl ? ' row-rtl' : '') + '" data-act="' + (author ? 'open-author' : 'open-folder') + '" data-i="' + i + '"><span class="go ic">' + (rtl ? "&#xF053;" : "&#xF054;") + '</span>' +
        '<div class="row-thumb ficon"><span class="ph ic">' + (author ? "&#xF007;" : "&#xF07B;") + '</span></div><div class="row-text"><div class="row-title">' + esc(b.title) + '</div>' +
        (meta ? '<div class="row-meta">' + meta + '</div>' : '') + '</div></div>';
}

function bookRow(b, i) {
    var thumb = "", rtl = isRTL(b.title), meta = [], rowMeta;
    if (b.kind !== "file" && coversOn()) {
        thumb = '<div class="row-thumb">' + coverHtml(b, "ph ic") + '</div>';
    } else if (b.kind === "file") {
        thumb = '<div class="row-thumb ficon"><span class="ph ic">&#xF02D;</span></div>';
    }
    if (b.size) { meta.push(b.size); }
    if (b.lang) { meta.push(b.lang); }
    if (b.year) { meta.push(b.year); }
    rowMeta = (b.format ? chipList(b.format) : (b.ctype === "article" ? chip("article") : '')) + esc(meta.join(" \u00B7 "));
    return '<div class="row' + (rtl ? ' row-rtl' : '') + '" data-act="open-book" data-i="' + i + '"><span class="go ic">' + (rtl ? "&#xF053;" : "&#xF054;") + '</span>' + thumb +
        '<div class="row-text"><div class="row-title">' + esc(b.title) + '</div>' +
        (b.author && b.author !== "Unknown author" ? '<div class="row-auth">' + esc(b.author) + '</div>' : '') +
        '<div class="row-meta">' + rowMeta + '</div></div></div>';
}

function loadList(L, apiPage, append) {
    var op = L.tab === "folder" ? "search" : TAB_OP[L.tab], params = { page: apiPage };
    if (L.tab === "search") { params.q = L.q; params.ctype = L.ctype; }
    if (L.tab === "folder") {
        params.q = L.q; params.u = L.folderURL;
        if (L.mode === "authors") { params.mode = "authors"; params.scope = "all"; }
        else if (L.author) { params.author = L.author; params.scope = "all"; }
        else if (L.scope === "all" && L.q) { params.scope = "all"; }
    }
    if (L.tab === "booklist") { params.id = L.booklist.id; }
    showError("");
    request(op, params, function (v) {
        if (S.L !== L) { return; }
        if (!v.ok) { renderListScreen(); failDialog(v, function () { loadList(L, apiPage, append); }); return; }
        L.loaded = true;
        L.apiPage = apiPage;
        L.has_more = !!v.has_more;
        L.total = v.total || 0;
        if (v.crumb !== undefined) { L.crumb = v.crumb; }
        L.note = v.filters_ignored ? "The server refused the filtered list; showing the unfiltered one." : (v.partial ? "This index is partial (a limit was reached or it was stopped)." : "");
        if (L.tab === "booklists") { L.lists = v.lists || []; }
        else if (append) { L.books = L.books.concat(v.books || []); }
        else { L.books = v.books || []; L.page = 0; }
        if (append) { L.page++; }
        if (S.view === "folder") { byId("title").innerHTML = esc(viewTitle()); }
        renderListScreen();
    });
}

function doFilter() {
    var L = S.L, el = byId("q");
    if (!L || L.tab !== "folder") { return; }
    L.q = el ? el.value.replace(/^\s+|\s+$/g, "") : "";
    if (el && el.blur) { el.blur(); }
    L.mode = ""; L.author = "";
    L.books = []; L.page = 0; L.loaded = false;
    loadList(L, 1, false);
}

function openAuthor(b) {
    var nl = newList("folder");
    nl.folderURL = S.L.folderURL; nl.author = b.title; nl.scope = "all";
    S.stack.push({ view: "folder", L: S.L, B: S.B });
    S.L = nl; S.view = "folder";
    render();
    loadList(nl, 1, false);
}

function showAuthors() {
    var L = S.L;
    if (!L) { return; }
    var nl = newList("folder");
    nl.folderURL = L.folderURL; nl.mode = "authors"; nl.scope = "all";
    S.stack.push({ view: "folder", L: L, B: S.B });
    S.L = nl; S.view = "folder";
    render();
    loadList(nl, 1, false);
}

function idxLineText() {
    var st = S.status || {}, idx = st.index || {}, cfg = folderCfg(S.src);
    if (idx.running && idx.id === S.src) { return "Indexing... " + esc(idx.msg || "") + ' <button type="button" data-act="f-stop">Stop</button>'; }
    if (idx.id === S.src && idx.err) { return "Indexing failed: " + esc(idx.err); }
    if (cfg && cfg.index_count) { return cfg.index_count + " items indexed" + (cfg.indexed_at ? " \u00B7 " + new Date(cfg.indexed_at * 1000).toISOString().substring(0, 10) : ""); }
    return "Not indexed yet: searching covers only this folder.";
}

function updateIdxLine() {
    var el = byId("idx-line");
    if (el && S.view === "folder" && !S.ov) { el.innerHTML = idxLineText(); }
}

function failDialog(v, retry) {
    var code = v.code || "", text = v.error || "Something went wrong.";
    if (S.ov && S.ov.kind === "fail") { closeOverlay(); }
    openOverlay({ kind: "fail", title: "Could not complete", text: text, code: code, retry: retry || null, anna: S.src === "anna" });
}

/* ------------------------------------------------------------------ downloads screen */

function openDownloads() {
    if (S.view !== "downloads") { S.stack.push({ view: S.view, L: S.L, B: S.B }); }
    S.view = "downloads";
    S.localFiles = null;
    render();
    request("quota", {}, function (v) { if (S.view === "downloads") { renderDownloads(); } });
    request("local_scan", {}, function (v) {
        if (v.ok) { S.localFiles = v.files || []; S.localDir = v.dir || ""; }
        if (S.view === "downloads") { renderDownloads(); }
    });
}

function dlStateText(d) {
    if (d.state === "queued") { return "Waiting in the queue"; }
    if (d.state === "link") { return "Getting the download link..."; }
    if (d.state === "downloading") { return "Downloading " + fmtBytes(d.bytes) + (d.total > 0 ? " of " + fmtBytes(d.total) : ""); }
    if (d.state === "done") { return "Saved to " + d.path; }
    if (d.state === "cancelled") { return "Cancelled"; }
    return "Failed: " + (d.error || "unknown error");
}

function renderDownloads() {
    var st = S.status || {}, d = (st.downloads || []).slice(0).reverse(), i, h = "", f, active = false, pct;
    if (st.logged_in && st.quota_limit >= 0) { h += '<div class="box">Downloads today: ' + st.quota_today + ' of ' + st.quota_limit + '</div>'; }
    h += '<div class="section-title">This session</div>';
    if (!d.length) { h += '<div class="empty">No downloads yet. Open a book and tap Download.</div>'; }
    for (i = 0; i < d.length; i++) {
        h += '<div class="dl"><div class="dl-t">' + esc(d[i].title) + '</div><div class="dl-s">' + esc(dlStateText(d[i])) + '</div>';
        if (d[i].state === "downloading" && d[i].total > 0) {
            pct = Math.min(100, Math.round(d[i].bytes * 100 / d[i].total));
            h += '<div class="bar"><i style="width:' + pct + '%"></i></div>';
        }
        if (d[i].state === "queued" || d[i].state === "link" || d[i].state === "downloading") {
            active = true;
            h += '<button type="button" data-act="dl-cancel" data-id="' + esc(d[i].id) + '">Cancel</button>';
        }
        h += '</div>';
    }
    if (d.length) { h += '<button type="button" data-act="dl-clear">Clear finished</button>'; }
    h += '<div class="section-title">Files in ' + esc(S.localDir || setting("download_dir") || "") + '</div>';
    if (S.localFiles === null) { h += '<div class="empty">Reading folder...</div>'; }
    else if (!S.localFiles.length) { h += '<div class="empty">No files yet.</div>'; }
    else {
        for (i = 0; i < S.localFiles.length && i < 30; i++) {
            f = S.localFiles[i];
            h += '<div class="dl"><div class="dl-t">' + esc(f.path) + '</div><div class="dl-s">' + esc(f.size) +
                ' <button type="button" data-act="file-del" data-i="' + i + '">Delete</button></div></div>';
        }
        if (S.localFiles.length > 30) { h += '<div class="mini">Showing the 30 newest of ' + S.localFiles.length + '.</div>'; }
    }
    h += '<div class="hint">New books appear on the Kindle Home screen after it indexes the folder (a minute, or after a restart).</div>';
    byId("screen").innerHTML = h;
}

function dlAct(act, n) {
    var i = parseInt(n.getAttribute("data-i"), 10);
    if (act === "dl-cancel") { cmd("dl_cancel", { id: n.getAttribute("data-id") }); setTimeout(pollStatus, 600); }
    else if (act === "dl-clear") { cmd("dl_clear"); setTimeout(pollStatus, 500); }
    else if (act === "file-del") {
        var f = S.localFiles && S.localFiles[i];
        if (f) {
            openOverlay({ kind: "confirm", title: "Delete file?", text: f.path, yes: "file-del-yes", idx: i });
        }
    }
}

/* ------------------------------------------------------------------ overlay */

function openOverlay(o) {
    if (S.ov) { S.ovStack.push(S.ov); }
    S.ov = o;
    byId("overlay").style.display = "";
    renderOverlay();
}

function maskTick() {
    var ob = byId("overlay-body"), ins, i, el, m, n;
    try { ins = ob.getElementsByTagName("input"); } catch (e) { return; }
    for (i = 0; i < ins.length; i++) {
        el = ins[i];
        if (el.type !== "password" || !el.id) { continue; }
        m = byId("m-" + el.id.substring(2));
        if (!m) { continue; }
        n = (el.value || "").length;
        var stars = "", k;
        for (k = 0; k < n && k < 60; k++) { stars += "*"; }
        m.innerHTML = n ? "Typed: " + stars + " (" + n + " characters)" : "Typed: (nothing yet)";
    }
}

function closeOverlay() {
    if (S.maskTimer) { clearInterval(S.maskTimer); S.maskTimer = null; }
    S.ov = null; S.ovStack = [];
    byId("overlay").style.display = "none";
}

function overlayBack() {
    if (S.ovStack.length) { S.ov = S.ovStack.pop(); renderOverlay(); }
    else { closeOverlay(); }
}

function replaceOverlay(o) { S.ov = o; renderOverlay(); }

function oBtn(act, label, extra) {
    return '<button type="button" data-act="' + act + '"' + (extra || '') + '>' + label + '</button> ';
}
function oMenu(act, label, sub) {
    return '<div class="pick" data-act="' + act + '">' + label + (sub ? ' <span class="mini">' + sub + '</span>' : '') + '</div>';
}
function oToggle(act, label, on) {
    return '<div class="pick" data-act="' + act + '"><span class="sw' + (on ? ' on' : '') + '">' + (on ? "ON" : "OFF") + '</span>' + label + '</div>';
}
function oCheck(act, label, on, radio) {
    return '<div class="pick' + (on ? ' selected' : '') + '" data-act="' + act + '">' + (on ? "\u2713 " : "") + label + '</div>';
}
function oStep(label, key, val, suffix) {
    return '<div class="set"><div class="set-label">' + label + '</div><div class="set-ctl"><button type="button" data-act="step:' + key + ':-1">-</button>' +
        '<span class="set-val">' + val + (suffix || "") + '</span><button type="button" data-act="step:' + key + ':1">+</button></div></div>';
}
function oArea(id, label, val) {
    return '<div class="form-row">' + label + '<br><textarea id="f-' + id + '" rows="4" style="width:96%;font-size:0.8em" autocomplete="off" autocapitalize="off">' + esc(val || "") + '</textarea></div>';
}
function oInput(id, label, val, type) {
    return '<div class="form-row">' + label + '<br><input type="' + (type || "text") + '" id="f-' + id + '" value="' + esc(val || "") + '" autocomplete="off" autocapitalize="off">' +
        (type === "password" ? ' <button type="button" data-act="pw:' + id + '">Show</button><div class="mask" id="m-' + id + '">Typed: (nothing yet)</div>' : '') + '</div>';
}

function langName(v) { var i; for (i = 0; i < LANGS.length; i++) { if (LANGS[i][1] === v) { return LANGS[i][0]; } } return v; }
function summary(arr, none) { return (arr && arr.length) ? arr.length + " selected" : none; }

function renderOverlay() {
    var o = S.ov, h = "", i, s = S.settings, st = S.status || {}, cats, c, a, start, total, pages;
    if (!o) { return; }
    byId("overlay-title").innerHTML = esc(o.title);
    if (S.versionBad && o.kind !== "about") { h += '<div class="errbox">' + esc(versionMsg()) + '</div>'; }
    byId("overlay-back").style.display = (S.ovStack.length ? "" : "none");
    switch (o.kind) {
    case "settings":
        h += '<div class="mini">Page ' + WAF_VERSION + ' / background program ' + esc(st.version || "old") + '</div>';
        h += '<div class="section-title">Library</div>';
        h += oMenu("o-sources", "Sources", (setting("sources") || []).length + " added");
        h += oMenu("o-startpick", "Open at start", startName());
        h += '<div class="section-title">Z-Library</div>';
        h += oMenu("o-account", "Account", st.logged_in ? "signed in" : "not signed in");
        h += oMenu("o-link", "Server (Z-Library link)", esc(st.base || ""));
        h += '<div class="section-title">Anna\'s Archive</div>';
        h += oMenu("o-anna", "Server, sign-in, cookies, member key", esc(setting("anna_base") || "https://annas-archive.is"));
        h += '<div class="section-title">Everything</div>';
        h += oMenu("o-dlset", "Downloads", "");
        h += oMenu("o-view", "View settings", "");
        h += oMenu("o-searchopt", "Search options", "");
        h += oMenu("o-timeouts", "Timeout settings", "");
        h += oMenu("o-advanced", "Advanced", "");
        h += oMenu("o-about", "About", "");
        break;
    case "sources":
        h += '<div class="pick">Z-Library <span class="mini">built in</span></div><div class="pick">Anna\'s Archive <span class="mini">built in</span></div>';
        cats = setting("sources") || [];
        for (i = 0; i < cats.length; i++) {
            h += oMenu("srcopt:" + i, esc(cats[i].name), esc(cats[i].url) + (cats[i].index_count ? " \u00B7 " + cats[i].index_count + " items indexed" : " \u00B7 not indexed"));
        }
        h += oBtn("o-addsource", "Add a source");
        h += '<div class="hint">A source is a web page that lists folders and book files as links (an "index of" page, or islamport.com/kindle). Tap one to set up its index, so you can search every book and author in it.</div>';
        break;
    case "srcset":
        cats = folderCfg(o.id);
        if (!cats) { h += '<div class="empty">This source is gone.</div>'; break; }
        c = st.index || {};
        var running = c.running && c.id === o.id;
        h += '<div class="box"><b>' + esc(cats.name) + '</b><br>' + esc(cats.url) + '</div>';
        h += '<div class="box">' + (running ? esc(c.msg || "Working...") : (c.id === o.id && c.err ? "Failed: " + esc(c.err) : (cats.index_count ? cats.index_count + " items indexed" + (cats.indexed_at ? " on " + new Date(cats.indexed_at * 1000).toISOString().substring(0, 10) : "") + (c.id === o.id && c.msg ? "<br>" + esc(c.msg) : "") : "Not indexed yet. Tap the button below: books and authors are read in the background."))) + '</div>';
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        if (running) { h += oBtn("ix-stop", "Stop (kept so far, continue later)"); }
        else { h += oBtn("ix-build", cats.index_count ? "Update the index (books and authors)" : "Build the index (books and authors)"); }
        h += oBtn("ix-clear", "Clear the index") + oBtn("src-remove", "Remove this source");
        h += '<div class="hint">Only book names and author names are indexed. Authors come from the .opf file each book folder holds, when the site has them. The index keeps working in the background if you leave this page.</div>';
        break;
    case "ai":
        c = aiProv();
        h += '<div class="hint">Optional. The AI helper looks at a new source (folder counts and a few folder names, never book files) and suggests how to index it. Nothing is sent unless you save a key. Free tiers and model names change; if a model stops working, type another one.</div>';
        h += '<div class="section-title">Provider</div>';
        for (i = 0; i < AI_PROVIDERS.length; i++) {
            h += oCheck("aip:" + i, esc(AI_PROVIDERS[i].name) + (AI_PROVIDERS[i].free ? ' <span class="mini">free tier</span>' : '') + ((setting("has_ai_keys") || {})[AI_PROVIDERS[i].id] ? ' <span class="mini">key saved</span>' : ''), AI_PROVIDERS[i].id === c.id);
        }
        h += '<div class="section-title">' + esc(c.name) + '</div>';
        h += '<div class="hint">Get a key at ' + esc(c.where) + '.</div>';
        h += oInput("aimodel", "Model", (setting("ai_models") || {})[c.id] || c.models[0]);
        h += '<div class="hint">Suggestions (tap to use):</div>';
        for (i = 0; i < c.models.length; i++) { h += oMenu("aim:" + i, esc(c.models[i]), ""); }
        h += oInput("aikey", "API key (type or paste)", "", "password");
        h += ((setting("has_ai_keys") || {})[c.id] ? '<div class="hint">A key is saved for this provider. Leave the box empty to keep it.</div>' : '');
        if (o.err) { h += '<div class="errbox">' + esc(o.err) + '</div>'; }
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        h += oBtn("ai-ok", "Save") + oBtn("ai-file", "Load key from file") + oBtn("ai-test", "Test") + oBtn("ai-clear", "Remove key");
        h += '<div class="hint">File: copy ai_key.txt to /mnt/us/library/var/ over USB. First line the key; optional lines <b>provider=gemini</b> and <b>model=...</b>. Per-provider files ai_key_gemini.txt etc. also work.</div>';
        h += oToggle("tg:auto_index", "Look at and index new sources automatically", setting("auto_index"));
        break;
    case "addsource":
        h += oInput("sname", "Name", o.name || "") + oInput("surl", "Address of the page", o.url || "");
        h += '<div class="hint">Example: http://www.islamport.com/kindle/ . The app reads the site once to set up its index by itself.</div>';
        if (o.err) { h += '<div class="errbox">' + esc(o.err) + '</div>'; }
        h += oBtn("preset-islam", "Fill in islamport.com/kindle") + '<br>' + oBtn("addsource-ok", "Add source") + oBtn("o-cancel", "Cancel");
        break;
    case "startpick":
        h += oCheck("sp:", "Ask me every time (show the Library)", !setting("default_source"));
        a = allSources();
        for (i = 0; i < a.length; i++) { h += oCheck("sp:" + a[i].id, esc(a[i].name), setting("default_source") === a[i].id); }
        h += '<div class="hint">KUAL > Library > "Choose a source" always shows the choice.</div>';
        break;
    case "anna":
        h += '<div class="section-title">Server</div>' + oMenu("o-annaserver", "Server address", esc(setting("anna_base") || "https://annas-archive.is"));
        h += oToggle("tg:anna_autoswitch", "Switch to another server by itself when this one fails", setting("anna_autoswitch"));
        h += '<div class="section-title">Account</div>';
        h += '<div class="box">' + (setting("has_anna_cookie") ? "Cookies are saved. Use \"Check\" to see if you are still signed in." : "Not signed in.") + (o.msg ? "<br>" + esc(o.msg) : "") + '</div>';
        h += oMenu("o-annakey", "Sign in with secret key", "") + oMenu("o-annamail", "Sign in with e-mail and password", "") +
            oMenu("o-annacookie", "Browser cookies", "for Google sign-in or a browser check") + oMenu("anna-verify", "Check that I am signed in", "") + oMenu("anna-signout", "Sign out (forget cookies)", "");
        h += '<div class="section-title">Fast downloads</div>' + oMenu("o-annamember", "Member key", setting("has_anna_key") ? "saved" : "none");
        break;
    case "annaserver":
        h += '<div class="box">Using: <b>' + esc(setting("anna_base") || "https://annas-archive.is") + '</b></div>';
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        h += oMenu("anna-check", "Check all servers", "which ones answer, and which show a browser check") + oMenu("o-annaaddr", "Type an address", "");
        if (o.servers && o.servers.length) {
            h += '<div class="section-title">Tap a server to use it</div>';
            for (i = 0; i < o.servers.length; i++) {
                h += oMenu("asrv:" + i, esc(o.servers[i].url), o.servers[i].status === "ok" ? "answers (" + o.servers[i].ms + " ms)" : (o.servers[i].status === "check" ? "shows a browser check - needs cookies" : "not reachable"));
            }
        }
        break;
    case "annaaddr":
        h += oInput("abase", "Server address", setting("anna_base") || "https://annas-archive.is") + oBtn("annaaddr-ok", "Save") + oBtn("o-cancel", "Cancel");
        break;
    case "annakey":
        h += '<div class="hint">The secret key from Anna\'s Archive account page (Account > Secret key). It is only used to sign in; the app keeps the cookies the site gives back.</div>';
        h += oInput("akeylogin", "Secret key", "", "password");
        if (o.err) { h += '<div class="errbox">' + esc(o.err) + '</div>'; }
        h += oBtn("anna-key-ok", "Sign in") + oBtn("o-cancel", "Cancel");
        break;
    case "annamail":
        h += oInput("aemail", "E-mail", "") + oInput("apass", "Password", "", "password");
        h += '<div class="hint">Google sign-in cannot be used here; sign in on a computer and use "Browser cookies" instead.</div>';
        if (o.err) { h += '<div class="errbox">' + esc(o.err) + '</div>'; }
        h += oBtn("anna-mail-ok", "Sign in") + oBtn("o-cancel", "Cancel");
        break;
    case "annacookie":
        h += '<div class="hint"><b>When this helps:</b> you sign in with Google, or the site shows a browser check the app cannot pass. Do this on your computer: open the Anna\'s Archive site in your browser and sign in (or pass the check). Press F12, open the Network tab, reload the page, click the first request, and in Request Headers copy the lines <b>cookie</b> and <b>user-agent</b>.<br>' +
            'Easiest: save them as a text file named <b>anna_cookie.txt</b> (first line: the cookie value, second line: <b>User-Agent: </b> followed by the user-agent), copy it to <b>/mnt/us/library/var/</b> over USB, then tap "Load from file".</div>';
        h += oBtn("anna-cookie-file", "Load from file");
        h += oArea("acookie", "Or paste the cookie here", "") + oInput("aua", "User-agent of that browser (optional)", setting("anna_ua") || "");
        if (o.err) { h += '<div class="errbox">' + esc(o.err) + '</div>'; }
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        h += oBtn("anna-cookie-ok", "Save") + oBtn("o-cancel", "Close");
        break;
    case "annamember":
        h += '<div class="hint">A member secret key (from your account page) lets the app use the site\'s official fast-download service when the site offers it.</div>';
        h += oInput("akey", "Member secret key", "", "password") + (setting("has_anna_key") ? '<div class="hint">A key is saved. Leave empty to keep it.</div>' : '');
        h += oBtn("anna-key-save", "Save") + oBtn("anna-clearkey", "Remove key") + oBtn("o-cancel", "Close");
        break;
    case "account":
        h += '<div class="box">' + (st.logged_in ? "Signed in" + (st.email ? " as " + esc(st.email) : " with a saved session") + "." : "Not signed in.") +
            (st.quota_limit >= 0 && st.logged_in ? "<br>Downloads today: " + st.quota_today + " / " + st.quota_limit : "") +
            (st.from_file ? "<br>Some values come from var/library_credentials.json, which overrides these settings." : "") + '</div>';
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        h += oMenu("o-cred", "Set credentials (email and password)", "");
        h += oMenu("o-verify", "Verify account / show download quota", "");
        h += oMenu("o-session", "Use a session instead (userid + userkey)", "");
        h += oMenu("o-clearcred", "Clear credentials", "");
        h += oMenu("o-clearsess", "Clear user session", "");
        break;
    case "cred":
        h += oInput("email", "Email", s.email || st.email || "") + oInput("password", "Password", "", "password");
        h += '<div class="hint">Stored on the Kindle in /mnt/us/library/var/settings.json, in plain text, like the KOReader plugin does.</div>';
        if (o.err) { h += '<div class="box">' + esc(o.err) + '</div>'; }
        h += oBtn("cred-ok", "Sign in") + oBtn("o-cancel", "Cancel");
        break;
    case "session":
        h += '<div class="hint">Sign in to Z-Library in a browser and copy the remix_userid and remix_userkey cookies here. No email or password is needed; these sessions do not expire.</div>';
        h += oInput("uid", "remix_userid", "") + oInput("ukey", "remix_userkey", "");
        h += oBtn("session-ok", "Save session") + oBtn("o-cancel", "Cancel");
        break;
    case "link":
        h += '<div class="box">Current server:<br><b>' + esc(st.base || "") + '</b></div>';
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        h += oMenu("link-auto", "Auto-discover a working server", "tries the known servers and picks the fastest");
        h += oMenu("link-set", "Set the server address by hand", "");
        if (o.mirrors && o.mirrors.length) {
            h += '<div class="section-title">Servers that answered (tap to use)</div>';
            for (i = 0; i < o.mirrors.length; i++) { h += oMenu("mirror:" + i, esc(o.mirrors[i].url), o.mirrors[i].ms + " ms"); }
        }
        break;
    case "linkform":
        h += oInput("url", "Server address", (st.base || "")) + '<div class="hint">For example https://z-lib.fo - use Auto-discover if you do not know one that works.</div>';
        h += oBtn("linkform-ok", "Save") + oBtn("o-cancel", "Cancel");
        break;
    case "dlset":
        h += oMenu("o-folder", "Download folder", esc(s.download_dir || ""));
        h += oToggle("tg:ask_category", "Ask for a category when downloading", s.ask_category);
        h += oMenu("o-cats", "Download categories", (s.categories || []).length + " defined");
        h += oToggle("tg:author_folders", "Author folders (one folder per author)", s.author_folders);
        h += '<div class="hint">Categories are folders inside the download folder. They are offered when you tap Download if the first switch is on.</div>';
        break;
    case "folder":
        h += oInput("dir", "Download folder", s.download_dir || "") + '<div class="hint">Use a folder under /mnt/us/documents so the Kindle library can find the books.</div>';
        if (o.err) { h += '<div class="box">' + esc(o.err) + '</div>'; }
        h += oBtn("folder-ok", "Save") + oBtn("o-cancel", "Cancel");
        break;
    case "cats":
        cats = s.categories || [];
        if (!cats.length) { h += '<div class="empty">No categories yet.</div>'; }
        for (i = 0; i < cats.length; i++) { h += oMenu("cat:" + i, esc(cats[i].name), (cats[i].subs || []).length + " sub-categories"); }
        h += oBtn("cat-add", "Add category");
        break;
    case "cat":
        c = (s.categories || [])[o.idx];
        if (!c) { h += '<div class="empty">Gone.</div>'; break; }
        for (i = 0; i < (c.subs || []).length; i++) {
            h += '<div class="pick">' + esc(c.subs[i]) + ' <button type="button" data-act="sub-del:' + i + '">Remove</button></div>';
        }
        h += oBtn("sub-add", "Add sub-category") + oBtn("cat-del", "Delete category");
        break;
    case "nameform":
        h += oInput("name", o.label, "") + oBtn("nameform-ok", "Save") + oBtn("o-cancel", "Cancel");
        break;
    case "view":
        h += oToggle("tg:cover_search", "Search covers", s.cover_search);
        h += oStep("Search items per page", "search_per_page", s.search_per_page, "");
        h += oToggle("tg:cover_browse", "Browse covers", s.cover_browse);
        h += oStep("Browse items per page", "browse_per_page", s.browse_per_page, "");
        h += oStep("Text size (description, comments)", "font_size", s.font_size, "");
        h += oStep("Space kept free at the bottom (pixels)", "bottom_margin", s.bottom_margin || 140, "");
        h += '<div class="hint">If the Up/Down buttons or the last line are cut off at the bottom of the screen, raise this; lower it to use more of the screen.</div>';
        break;
    case "searchopt":
        h += oMenu("o-langs", "Select search languages", summary(s.languages, "all languages"));
        h += oMenu("o-exts", "Select search formats", summary(s.extensions, "all formats"));
        h += oMenu("o-order", "Select search order", orderName(s.order));
        h += oMenu("o-ctype", "Search for: " + (s.content_type === "article" ? "Articles" : "Books"), "tap to switch");
        break;
    case "langs":
        total = LANGS.length; pages = Math.ceil(total / LANG_PAGE);
        start = (o.page || 0) * LANG_PAGE;
        for (i = start; i < Math.min(total, start + LANG_PAGE); i++) {
            h += oCheck("lang:" + i, esc(LANGS[i][0]), inList(s.languages, LANGS[i][1]) >= 0);
        }
        h += '<div class="ov-pager"><button type="button" data-act="lg-prev"' + ((o.page || 0) <= 0 ? ' disabled' : '') + '>&#xF053;</button> ' +
            ((o.page || 0) + 1) + ' / ' + pages + ' <button type="button" data-act="lg-next"' + ((o.page || 0) >= pages - 1 ? ' disabled' : '') + '>&#xF054;</button> ' +
            oBtn("lg-clear", "Clear all") + '</div>';
        break;
    case "exts":
        for (i = 0; i < EXTS.length; i++) { h += oCheck("ext:" + i, EXTS[i], inList(s.extensions, EXTS[i]) >= 0); }
        h += oBtn("ex-clear", "Clear all");
        break;
    case "order":
        for (i = 0; i < ORDERS.length; i++) { h += oCheck("ord:" + i, esc(ORDERS[i][1]), (s.order || "") === ORDERS[i][0]); }
        break;
    case "timeouts":
        a = [["login", "Login"], ["search", "Search"], ["details", "Book details"], ["recommended", "Recommended"], ["popular", "Popular / lists"], ["download", "Download"], ["cover", "Covers"], ["comments", "Comments"]];
        h += '<div class="hint">Seconds: wait for the server to start answering / limit for the whole request (-1 = none).</div>';
        for (i = 0; i < a.length; i++) {
            c = (s.timeouts || {})[a[i][0]] || [15, 15];
            h += '<div class="set"><div class="set-label">' + a[i][1] + '</div><div class="set-ctl">' +
                '<button type="button" data-act="to:' + a[i][0] + ':b:-5">-</button><span class="set-val">' + c[0] + '</span><button type="button" data-act="to:' + a[i][0] + ':b:5">+</button> / ' +
                '<button type="button" data-act="to:' + a[i][0] + ':t:-5">-</button><span class="set-val">' + c[1] + '</span><button type="button" data-act="to:' + a[i][0] + ':t:5">+</button></div></div>';
        }
        h += oBtn("to-reset", "Reset to defaults");
        break;
    case "advanced":
        if (o.msg) { h += '<div class="box">' + esc(o.msg) + '</div>'; }
        h += oMenu("o-clearcred", "Clear credentials", "");
        h += oMenu("o-clearsess", "Clear user session", "");
        h += oMenu("adv-cache", "Clear runtime cache", "forgets the server redirect and favorites cache");
        h += oMenu("adv-covers", "Clear cover cache", "");
        h += oToggle("tg:detailed_log", "Detailed logging", s.detailed_log);
        h += oMenu("o-ua", "User agent", esc(s.user_agent || "default"));
        h += oToggle("tg:insecure_tls", "Skip TLS certificate checks (not recommended)", s.insecure_tls);
        break;
    case "uaform":
        h += oInput("ua", "User agent (empty = default)", s.user_agent || "") + oBtn("ua-ok", "Save") + oBtn("o-cancel", "Cancel");
        break;
    case "about":
        h += '<div class="box"><b>Library for Kindle</b><br>Page ' + WAF_VERSION + ', background program ' + esc(st.version || "?") + '<br>Browse and download books from Z-Library (a port of the KOReader library plugin 1.0.65), Anna\'s Archive, and websites you add yourself. ' +
            'Sites change without notice; when a source stops working, that is usually the reason.<br>Please respect copyright law.</div>';
        break;
    case "catpick":
        h += oMenu("cp:-1:-1", "No category", "");
        cats = s.categories || [];
        for (i = 0; i < cats.length; i++) {
            h += oMenu("cp:" + i + ":-1", esc(cats[i].name), "");
            for (a = 0; a < (cats[i].subs || []).length; a++) { h += oMenu("cp:" + i + ":" + a, "&nbsp;&nbsp;&nbsp;" + esc(cats[i].name) + " / " + esc(cats[i].subs[a]), ""); }
        }
        break;
    case "confirm":
        h += '<div class="box">' + esc(o.text) + '</div>' + oBtn(o.yes, "Yes") + oBtn("o-cancel", "No");
        break;
    case "fail":
        h += '<div class="box">' + esc(o.text) + '</div>';
        if (o.retry) { h += oBtn("f-retry", "Retry"); }
        if (!o.anna && (o.code === "dns" || o.code === "blocked" || o.code === "net" || o.code === "timeout")) { h += oBtn("f-discover", "Auto-discover server"); }
        if (o.anna && (o.code === "dns" || o.code === "net" || o.code === "timeout")) { h += oBtn("f-annaserver", "Choose another server"); }
        if (o.code === "auth" && !o.anna) { h += oBtn("f-signin", "Sign in"); }
        if (o.code === "noindex") { h += oBtn("f-buildindex", "Set up the index"); }
        if (o.anna && (o.code === "blocked" || o.code === "auth" || o.code === "nodl")) { h += oBtn("f-annaset", "Anna\'s Archive settings"); }
        h += oBtn("o-cancel", "Close");
        break;
    }
    byId("overlay-body").innerHTML = h;
    if (h.indexOf('type="password"') >= 0) { if (!S.maskTimer) { S.maskTimer = setInterval(maskTick, 350); } }
    else if (S.maskTimer) { clearInterval(S.maskTimer); S.maskTimer = null; }
    setTimeout(fitOverlay, 30);
}

function startName() {
    var d = setting("default_source");
    if (!d) { return "ask every time"; }
    var x = srcDef(d);
    return x ? esc(x.name) : "ask every time";
}

function orderName(v) { var i; for (i = 0; i < ORDERS.length; i++) { if (ORDERS[i][0] === (v || "")) { return ORDERS[i][1]; } } return v; }
function val(id) { var e = byId("f-" + id); return e ? e.value : ""; }


function afterSet() { setTimeout(loadSettingsFile, 700); }

function setKey(k, v) { S.settings[k] = v; cmd("set", { key: k, value: v }); afterSet(); }

function toggleList(key, arr, v) {
    var i = inList(arr, v);
    if (i >= 0) { arr.splice(i, 1); } else { arr.push(v); }
    S.settings[key] = arr;
    cmd("set_list", { key: key, value: arr.join(",") });
    afterSet();
}

function overlayAct(act, n) {
    var o = S.ov, s = S.settings, p = act.split(":"), i;
    if (!o) { return; }
    if (act === "o-cancel") { overlayBack(); return; }
    if (p[0] === "pw") {
        var pe = byId("f-" + p[1]);
        if (pe) {
            var hide = pe.type === "text";
            try { pe.type = hide ? "password" : "text"; } catch (e) {}
            if (n) { n.innerHTML = hide ? "Show" : "Hide"; }
        }
    }
    else if (act === "o-ai") { openOverlay({ kind: "ai", title: "AI helper" }); }
    else if (p[0] === "aip") { S.settings.ai_provider = AI_PROVIDERS[parseInt(p[1], 10)].id; cmd("ai_set", { provider: S.settings.ai_provider }); o.err = ""; o.msg = ""; afterSet(); renderOverlay(); }
    else if (p[0] === "aim") { byId("f-aimodel").value = aiProv().models[parseInt(p[1], 10)]; }
    else if (act === "ai-ok") {
        cmd("ai_set", { provider: aiProv().id, model: val("aimodel"), key: val("aikey") });
        o.err = ""; o.msg = "Saved."; afterSet(); setTimeout(renderOverlay, 900);
    }
    else if (act === "ai-file") {
        o.msg = "Reading the file..."; o.err = ""; renderOverlay();
        request("ai_key_file", { provider: aiProv().id }, function (v) {
            if (S.ov !== o) { return; }
            if (!v.ok) { o.err = v.error || "No file."; o.msg = ""; } else { o.err = ""; o.msg = "Key loaded for " + v.provider + "."; loadSettingsFile(); }
            renderOverlay();
        });
    }
    else if (act === "ai-test") {
        o.msg = "Testing..."; o.err = ""; renderOverlay();
        request("ai_test", {}, function (v) {
            if (S.ov !== o) { return; }
            if (!v.ok) { o.err = v.error || "The test failed."; o.msg = ""; } else { o.err = ""; o.msg = "Works: " + v.provider + " / " + v.model + " answered \"" + v.reply + "\"."; }
            renderOverlay();
        });
    }
    else if (act === "ai-clear") { cmd("ai_set", { provider: aiProv().id, clear_key: "1" }); if (S.settings.has_ai_keys) { S.settings.has_ai_keys[aiProv().id] = false; } afterSet(); o.msg = "Key removed."; renderOverlay(); }
    else if (p[0] === "srcopt") { var cfgx = (setting("sources") || [])[parseInt(p[1], 10)]; if (cfgx) { openOverlay({ kind: "srcset", title: cfgx.name, id: cfgx.id }); } }
    else if (p[0] === "sx") {
        var cs = folderCfg(o.id), nk = p[1] === "books" ? "index_books" : (p[1] === "opf" ? "index_opf" : "index_authors");
        if (cs) { cs[nk] = !cs[nk]; cmd("source_set", { id: o.id, books: cs.index_books ? "1" : "0", authors: cs.index_authors ? "1" : "0", opf: cs.index_opf ? "1" : "0" }); afterSet(); renderOverlay(); }
    }
    else if (p[0] === "sstep") {
        var cs2 = folderCfg(o.id), dd = parseInt(p[2], 10);
        if (cs2) {
            if (p[1] === "depth") { cs2.index_depth = Math.max(1, Math.min(5, (cs2.index_depth || 2) + dd)); cmd("source_set", { id: o.id, depth: cs2.index_depth }); }
            else { cs2.author_level = Math.max(0, Math.min(4, (cs2.author_level || 0) + dd)); cmd("source_set", { id: o.id, level: cs2.author_level }); }
            afterSet(); renderOverlay();
        }
    }
    else if (act === "ix-build") {
        if (S.versionBad) { o.msg = versionMsg(); renderOverlay(); return; }
        o.msg = "Looking at the site, then reading it in the background...";
        renderOverlay();
        request("index_build", { id: o.id }, function (v) {
            if (S.ov !== o) { return; }
            if (!v.ok) { o.msg = v.error || "Could not start."; if (v.code === "oldlib") { showVersionBanner(); } }
            else { o.msg = "Started. You can leave this page: it keeps working and the count updates here."; loadSettingsFile(); }
            setTimeout(pollStatus, 500);
            renderOverlay();
        });
    }
    else if (act === "ix-authors") { cmd("index_authors", { id: o.id }); o.msg = ""; setTimeout(pollStatus, 700); setTimeout(renderOverlay, 900); }
    else if (act === "ix-stop") { cmd("index_cancel"); setTimeout(pollStatus, 700); }
    else if (act === "ix-clear") { cmd("index_clear", { id: o.id }); afterSet(); o.msg = "Index cleared."; o.analysis = null; renderOverlay(); }
    else if (act === "ix-analyze" || act === "ix-ai") {
        var ai = act === "ix-ai";
        if (ai && !((setting("has_ai_keys") || {})[aiProv().id] || (aiProv().id === "anthropic" && setting("has_ai_key")))) { o.msg = "Save an API key for " + aiProv().name + " first (Settings > AI helper). The simple analysis does not need one."; renderOverlay(); return; }
        o.msg = ai ? "Asking the AI helper..." : "Looking at the site..."; renderOverlay();
        request("index_analyze", { id: o.id, ai: ai ? "1" : "0", apply: ai ? "1" : "0", start: ai ? "1" : "0" }, function (v) {
            if (S.ov !== o) { return; }
            if (!v.ok) { o.msg = v.error || "Could not analyze this source."; renderOverlay(); return; }
            o.analysis = v; o.msg = ai ? (v.started ? "Settings applied. Building the index in the background." : (v.start_error || "Settings applied.")) : "";
            loadSettingsFile(); setTimeout(pollStatus, 700); renderOverlay();
        });
    }
    else if (act === "ix-apply") {
        var sgn = o.analysis && o.analysis.suggestion;
        if (sgn) {
            cmd("source_set", { id: o.id, books: "1", authors: sgn.index_authors ? "1" : "0", opf: sgn.index_opf ? "1" : "0", depth: sgn.max_depth, level: sgn.author_level });
            setTimeout(function () { cmd("index_start", { id: o.id }); }, 500);
            o.msg = "Applied. Building the index in the background."; afterSet(); setTimeout(pollStatus, 1200); renderOverlay();
        }
    }
    else if (act === "src-remove") { cmd("del_source", { id: o.id }); afterSet(); setTimeout(function () { closeOverlay(); if (S.view === "home") { renderHome(); } }, 600); }
    else if (act === "o-annaserver") { openOverlay({ kind: "annaserver", title: "Anna's Archive server" }); }
    else if (act === "o-annaaddr") { openOverlay({ kind: "annaaddr", title: "Server address" }); }
    else if (act === "annaaddr-ok") { setKey("anna_base", val("abase")); overlayBack(); }
    else if (act === "anna-check") {
        o.msg = "Checking servers..."; renderOverlay();
        request("anna_discover", { apply: "0" }, function (v) {
            if (S.ov !== o) { return; }
            o.servers = v.servers || []; o.msg = v.message || (v.ok ? "Done." : (v.error || "")); renderOverlay();
        });
    }
    else if (p[0] === "asrv") { var sv = o.servers && o.servers[parseInt(p[1], 10)]; if (sv) { setKey("anna_base", sv.url); o.msg = "Using " + sv.url; renderOverlay(); } }
    else if (act === "o-annakey") { openOverlay({ kind: "annakey", title: "Secret key sign-in" }); }
    else if (act === "o-annamail") { openOverlay({ kind: "annamail", title: "E-mail sign-in" }); }
    else if (act === "o-annacookie") { openOverlay({ kind: "annacookie", title: "Browser cookies" }); }
    else if (act === "o-annamember") { openOverlay({ kind: "annamember", title: "Member key" }); }
    else if (act === "anna-key-ok" || act === "anna-mail-ok") {
        var pr = act === "anna-key-ok" ? { mode: "key", key: val("akeylogin") } : { mode: "email", email: val("aemail"), password: val("apass") };
        if ((pr.mode === "key" && !pr.key) || (pr.mode === "email" && (!pr.email || !pr.password))) { o.err = "Fill in the sign-in details."; renderOverlay(); return; }
        o.err = ""; byId("overlay-body").innerHTML = '<div class="box">Signing in to Anna\'s Archive...</div>';
        request("anna_login", pr, function (v) {
            if (S.ov !== o) { return; }
            if (!v.ok) { o.err = v.error || "Sign-in failed."; renderOverlay(); return; }
            loadSettingsFile(); overlayBack();
            if (S.ov && S.ov.kind === "anna") { S.ov.msg = "Signed in."; renderOverlay(); }
        });
    }
    else if (act === "anna-cookie-ok") {
        cmd("anna_cookie", { cookie: val("acookie"), ua: val("aua"), clear_ua: val("aua") ? "0" : "1" });
        afterSet(); o.msg = "Saved."; o.err = ""; setTimeout(renderOverlay, 900);
    }
    else if (act === "anna-cookie-file") {
        o.msg = "Reading var/anna_cookie.txt..."; renderOverlay();
        request("anna_cookie_file", {}, function (v) {
            if (S.ov !== o) { return; }
            if (!v.ok) { o.err = v.error || "No file."; o.msg = ""; } else { o.err = ""; o.msg = "Cookies loaded from the file."; loadSettingsFile(); }
            renderOverlay();
        });
    }
    else if (act === "anna-verify") {
        o.msg = "Checking..."; renderOverlay();
        request("anna_verify", {}, function (v) { if (S.ov !== o) { return; } o.msg = v.ok ? v.message : (v.error || "Could not check."); renderOverlay(); });
    }
    else if (act === "anna-signout") { cmd("anna_cookie", { cookie: "" }); afterSet(); o.msg = "Cookies forgotten."; setTimeout(renderOverlay, 900); }
    else if (act === "anna-key-save") { if (val("akey")) { cmd("set", { key: "anna_key", value: val("akey") }); afterSet(); } overlayBack(); }
    else if (act === "f-buildindex") { closeOverlay(); openOverlay({ kind: "srcset", title: "Index of " + srcName(), id: S.src }); }
    else if (act === "f-annaset") { closeOverlay(); openOverlay({ kind: "anna", title: "Anna's Archive" }); }
    else if (act === "f-annaserver") { closeOverlay(); openOverlay({ kind: "annaserver", title: "Anna's Archive server" }); }
    else if (act === "o-sources") { openOverlay({ kind: "sources", title: "Sources" }); }
    else if (act === "o-startpick") { openOverlay({ kind: "startpick", title: "Open at start" }); }
    else if (act === "o-anna") { openOverlay({ kind: "anna", title: "Anna's Archive" }); }
    else if (act === "o-addsource") { openOverlay({ kind: "addsource", title: "Add a source" }); }
    else if (act === "preset-islam") { byId("f-sname").value = "Arabic Kindle Books"; byId("f-surl").value = "http://www.islamport.com/kindle/"; }
    else if (act === "addsource-ok") {
        var sn = val("sname"), su = val("surl");
        if (!sn || !su) { o.name = sn; o.url = su; o.err = "Give the source a name and an address."; renderOverlay(); return; }
        cmd("add_source", { name: sn, url: su, id: "s" + new Date().getTime().toString(36), auto: "0" });
        afterSet();
        o.err = ""; o.name = ""; o.url = "";
        setTimeout(function () {
            if (S.ov === o) { overlayBack(); }
            if (S.view === "home") { renderHome(); }
            showError("Source added. Open it and tap Index > Build the index to read its books and authors.");
        }, 900);
    }
    else if (p[0] === "src-del") {
        var sd = (setting("sources") || [])[parseInt(p[1], 10)];
        if (sd) { cmd("del_source", { id: sd.id }); S.settings.sources.splice(parseInt(p[1], 10), 1); afterSet(); renderOverlay(); if (S.view === "home") { renderHome(); } }
    }
    else if (p[0] === "sp") { setKey("default_source", p[1] || ""); renderOverlay(); }
    else if (act === "anna-ok") {
        setKey("anna_base", val("abase"));
        if (val("akey")) { cmd("set", { key: "anna_key", value: val("akey") }); afterSet(); }
        overlayBack();
    }
    else if (act === "anna-clearkey") { cmd("set", { key: "anna_key", value: "" }); S.settings.has_anna_key = false; afterSet(); renderOverlay(); }
    else if (act === "o-account") { openOverlay({ kind: "account", title: "Account" }); }
    else if (act === "o-link") { openOverlay({ kind: "link", title: "Z-Library link" }); }
    else if (act === "o-dlset") { openOverlay({ kind: "dlset", title: "Downloads" }); }
    else if (act === "o-view") { openOverlay({ kind: "view", title: "View settings" }); }
    else if (act === "o-searchopt") { openOverlay({ kind: "searchopt", title: "Search options" }); }
    else if (act === "o-timeouts") { openOverlay({ kind: "timeouts", title: "Timeout settings" }); }
    else if (act === "o-advanced") { openOverlay({ kind: "advanced", title: "Advanced" }); }
    else if (act === "o-about") { openOverlay({ kind: "about", title: "About" }); }
    else if (act === "o-cred") { openOverlay({ kind: "cred", title: "Set credentials" }); }
    else if (act === "o-session") { openOverlay({ kind: "session", title: "Use a session" }); }
    else if (act === "o-folder") { openOverlay({ kind: "folder", title: "Download folder" }); }
    else if (act === "o-cats") { openOverlay({ kind: "cats", title: "Download categories" }); }
    else if (act === "o-langs") { openOverlay({ kind: "langs", title: "Search languages", page: 0 }); }
    else if (act === "o-exts") { openOverlay({ kind: "exts", title: "Search formats" }); }
    else if (act === "o-order") { openOverlay({ kind: "order", title: "Search order" }); }
    else if (act === "o-ua") { openOverlay({ kind: "uaform", title: "User agent" }); }
    else if (act === "o-ctype") { setKey("content_type", s.content_type === "article" ? "book" : "article"); renderOverlay(); }
    else if (act === "cred-ok") {
        var em = val("email"), pw = val("password");
        o.err = ""; byId("overlay-body").innerHTML = '<div class="box">Signing in...</div>';
        request("login", { email: em, password: pw }, function (v) {
            if (!S.ov || S.ov !== o) { return; }
            if (!v.ok) { o.err = v.error || "Login failed"; renderOverlay(); return; }
            loadSettingsFile(); pollStatus();
            overlayBack();
            if (S.ov && S.ov.kind === "account") { S.ov.msg = "Signed in. Welcome!"; renderOverlay(); }
        });
    }
    else if (act === "o-verify") {
        o.msg = "Checking...";  renderOverlay();
        request("verify", {}, function (v) {
            if (!S.ov || S.ov !== o) { return; }
            o.msg = v.ok ? "Account OK. Downloads today: " + v.quota_today + " of " + v.quota_limit + "." : (v.error || "Could not verify.");
            pollStatus(); renderOverlay();
        });
    }
    else if (act === "session-ok") {
        cmd("set_session", { userid: val("uid"), userkey: val("ukey") }); afterSet(); setTimeout(pollStatus, 800);
        overlayBack();
    }
    else if (act === "o-clearcred") { cmd("clear_credentials"); afterSet(); setTimeout(pollStatus, 800); o.msg = "Credentials cleared."; renderOverlay(); }
    else if (act === "o-clearsess") { cmd("clear_session"); afterSet(); setTimeout(pollStatus, 800); o.msg = "Session cleared. You will need to sign in again."; renderOverlay(); }
    else if (act === "link-auto") {
        o.msg = "Looking for a working server..."; renderOverlay();
        request("discover", { apply: 1 }, function (v) {
            if (!S.ov || S.ov !== o) { return; }
            o.mirrors = v.mirrors || [];
            o.msg = v.ok ? "Using " + v.applied + " (fastest of " + o.mirrors.length + " that answered)." : (v.error || "No server answered.");
            loadSettingsFile(); setTimeout(pollStatus, 600); renderOverlay();
        });
    }
    else if (act === "link-set") { openOverlay({ kind: "linkform", title: "Server address" }); }
    else if (act === "linkform-ok") { cmd("set_base", { url: val("url") }); afterSet(); setTimeout(pollStatus, 800); overlayBack(); }
    else if (act.indexOf("mirror:") === 0) {
        i = parseInt(p[1], 10);
        if (o.mirrors && o.mirrors[i]) { cmd("set_base", { url: o.mirrors[i].url }); o.msg = "Using " + o.mirrors[i].url; afterSet(); setTimeout(pollStatus, 800); renderOverlay(); }
    }
    else if (act === "folder-ok") {
        var d = val("dir");
        if (!d || d.charAt(0) !== "/") { o.err = "The folder must be a full path, starting with /"; renderOverlay(); return; }
        setKey("download_dir", d); overlayBack();
    }
    else if (p[0] === "tg") { setKey(p[1], s[p[1]] ? "0" : "1"); S.settings[p[1]] = !s[p[1]]; renderOverlay(); }
    else if (p[0] === "step") {
        var lim = { search_per_page: [3, 12], browse_per_page: [3, 12], font_size: [1, 7], bottom_margin: [40, 400] }[p[1]], nv = (s[p[1]] || 0) + parseInt(p[2], 10) * (p[1] === "bottom_margin" ? 20 : 1);
        if (nv >= lim[0] && nv <= lim[1]) { setKey(p[1], nv); renderOverlay(); }
    }
    else if (p[0] === "lang") { toggleList("languages", s.languages || [], LANGS[parseInt(p[1], 10)][1]); renderOverlay(); }
    else if (act === "lg-prev") { o.page = Math.max(0, (o.page || 0) - 1); renderOverlay(); }
    else if (act === "lg-next") { o.page = (o.page || 0) + 1; renderOverlay(); }
    else if (act === "lg-clear") { S.settings.languages = []; cmd("set_list", { key: "languages", value: "" }); afterSet(); renderOverlay(); }
    else if (p[0] === "ext") { toggleList("extensions", s.extensions || [], EXTS[parseInt(p[1], 10)]); renderOverlay(); }
    else if (act === "ex-clear") { S.settings.extensions = []; cmd("set_list", { key: "extensions", value: "" }); afterSet(); renderOverlay(); }
    else if (p[0] === "ord") { setKey("order", ORDERS[parseInt(p[1], 10)][0]); renderOverlay(); }
    else if (p[0] === "to") {
        var cur = (s.timeouts || {})[p[1]] || [15, 15], b = cur[0], t = cur[1];
        if (p[2] === "b") { b = Math.max(3, Math.min(120, b + parseInt(p[3], 10))); }
        else { t = t + parseInt(p[3], 10); if (t < 5) { t = -1; } if (t > 600) { t = 600; } }
        s.timeouts[p[1]] = [b, t];
        cmd("set_timeout", { key: p[1], block: b, total: t }); afterSet(); renderOverlay();
    }
    else if (act === "to-reset") { cmd("reset_timeouts"); afterSet(); setTimeout(renderOverlay, 900); }
    else if (act === "adv-cache") { cmd("clear_cache"); o.msg = "Runtime cache cleared."; renderOverlay(); }
    else if (act === "adv-covers") {
        request("clear_covers", {}, function (v) {
            if (S.ov === o) { o.msg = v.count ? "Cleared " + fmtBytes(v.bytes) + " of cached covers." : "No cached covers to remove."; renderOverlay(); }
        });
    }
    else if (act === "ua-ok") { setKey("user_agent", val("ua")); overlayBack(); }
    else if (act === "cat-add") { openOverlay({ kind: "nameform", title: "New category", label: "Category name", then: "cat" }); }
    else if (act === "nameform-ok") {
        var nm = val("name");
        if (nm) {
            if (o.then === "cat") { cmd("cat_add", { name: nm }); s.categories = (s.categories || []).concat([{ name: nm, subs: [] }]); }
            else if (o.then === "sub") {
                cmd("sub_add", { name: o.catName, sub: nm });
                for (i = 0; i < s.categories.length; i++) { if (s.categories[i].name === o.catName) { s.categories[i].subs = (s.categories[i].subs || []).concat([nm]); } }
            }
            afterSet();
        }
        overlayBack();
    }
    else if (p[0] === "cat") { i = parseInt(p[1], 10); openOverlay({ kind: "cat", title: s.categories[i].name, idx: i }); }
    else if (act === "sub-add") { openOverlay({ kind: "nameform", title: "New sub-category", label: "Sub-category name", then: "sub", catName: s.categories[o.idx].name }); }
    else if (p[0] === "sub-del") {
        var cc = s.categories[o.idx], si = parseInt(p[1], 10);
        cmd("sub_del", { name: cc.name, sub: cc.subs[si] }); cc.subs.splice(si, 1); afterSet(); renderOverlay();
    }
    else if (act === "cat-del") { cmd("cat_del", { name: s.categories[o.idx].name }); s.categories.splice(o.idx, 1); afterSet(); overlayBack(); }
    else if (p[0] === "cp") {
        var ci = parseInt(p[1], 10), sj = parseInt(p[2], 10), cat = "", sub = "";
        if (ci >= 0) { cat = s.categories[ci].name; if (sj >= 0) { sub = s.categories[ci].subs[sj]; } }
        closeOverlay(); startDownload(cat, sub);
    }
    else if (act === "file-del-yes") {
        var f = S.localFiles && S.localFiles[o.idx];
        closeOverlay();
        if (f) { request("local_delete", { path: f.path }, function () { S.localFiles = null; renderDownloads(); request("local_scan", {}, function (v) { if (v.ok) { S.localFiles = v.files || []; } if (S.view === "downloads") { renderDownloads(); } }); }); }
    }
    else if (act === "f-retry") { var r = o.retry; closeOverlay(); if (r) { r(); } }
    else if (act === "f-discover") { closeOverlay(); openOverlay({ kind: "link", title: "Z-Library link" }); overlayAct("link-auto", null); }
    else if (act === "f-signin") { closeOverlay(); openOverlay({ kind: "cred", title: "Set credentials" }); }
}

/* ------------------------------------------------------------------ settings + status polling */

function loadSettingsFile() {
    getJSON("settings.json", function (err, v) {
        if (!err && v) {
            if (v.timeouts === undefined || v.timeouts === null) { v.timeouts = {}; }
            S.settings = v;
            S.settingsLoaded = true;
            if (S.ov) { renderOverlay(); }
        }
    });
}

function pollStatus() {
    getJSON("status.json", function (err, v) {
        if (err || !v) {
            showError("Daemon not answering. In KUAL: Z-Library > Restart daemon.");
            return;
        }
        S.status = v;
        if (v.version !== WAF_VERSION && !S.versionBad) { S.versionBad = true; showVersionBanner(); }
        var act = 0, i, sig = "";
        for (i = 0; i < (v.downloads || []).length; i++) {
            var d = v.downloads[i];
            sig += d.id + d.state + d.bytes + ";";
            if (d.state === "queued" || d.state === "link" || d.state === "downloading") { act++; }
        }
        byId("dl-badge").innerHTML = act ? "(" + act + ")" : "";
        if (S.wait) { setBusy(true); }
        var hsig = (v.logged_in ? 1 : 0) + ":" + v.quota_today + ":" + v.quota_limit;
        if (hsig !== S.homeSig) { S.homeSig = hsig; if (S.view === "home" && !S.ov) { renderHome(); } }
        if (sig !== S.lastDlSig) {
            S.lastDlSig = sig;
            if (S.view === "downloads" && !S.ov) { renderDownloads(); }
            if (S.view === "book" && !S.ov) { renderBook(); }
        }
        var ix = v.index || {}, isig = (ix.running ? 1 : 0) + ":" + ix.entries + ":" + ix.pages + ":" + (ix.err || "") + (ix.done ? "d" : "");
        if (isig !== S.idxSig) {
            S.idxSig = isig;
            updateIdxLine();
            if (S.ov && S.ov.kind === "srcset") { renderOverlay(); }
            if (S.view === "home" && !S.ov) { renderHome(); }
            if (ix.done && !ix.running) { loadSettingsFile(); }
        }
        if (S.ov && (S.ov.kind === "account" || S.ov.kind === "link")) { /* keep inputs; redraw only passive pages */ renderOverlay(); }
    });
}



/* ------------------------------------------------------------------ input hooks */

function pageContent(d) {
    if (S.ov) { scrollMove(d); return; }
    if (S.view === "text") { textPage(d); return; }
    if (scrollMove(d)) { return; }
    if (S.view === "text") { textPage(d); }
    else if (isListView(S.view)) { listPage(d); }
}

function applyOpen(view, src) {
    closeOverlay(); showText(false);
    S.stack = []; S.view = "home"; S.L = null; S.B = null; S.src = null;
    if (view === "picker") { render(); return; }
    if (view === "downloads") { openDownloads(); return; }
    if (view === "settings") { render(); openOverlay({ kind: "settings", title: "Settings" }); return; }
    var target = src || (view === "home" ? (setting("default_source") || "") : "zlib");
    if (!target || !srcDef(target)) { render(); return; }
    openSource(target);
    if (view === "search" || view === "popular" || view === "recommended" || view === "mybooks") {
        if (srcKind() === "folder") { return; }
        if (srcKind() === "anna" && (view === "recommended" || view === "mybooks")) { return; }
        openTab(view === "mybooks" ? "favorites" : view);
    }
}

function pollOpen() {
    if (!S.settingsLoaded) { return; }
    getJSON("open.json", function (err, v) {
        if (err || !v || typeof v.ts !== "number") { if (S.openTs === -1) { S.openTs = 0; applyOpen("home", ""); } return; }
        if (v.ts === S.openTs) { return; }
        S.openTs = v.ts;
        applyOpen(v.view, v.src || "");
    });
}



function controlTarget(node) {
    while (node) {
        var tag = node.tagName ? String(node.tagName).toLowerCase() : "";
        if (tag === "button" || tag === "input" || tag === "textarea") { return true; }
        node = node.parentNode;
    }
    return false;
}

function hookGestures() {
    try {
        var k = getKindle();
        if (!k || !k.gestures) { return; }
        k.gestures.onswipe = function (direction) {
            if (direction === "left" || direction === "up") { pageContent(1); }
            else if (direction === "right" || direction === "down") { pageContent(-1); }
        };
    } catch (e) {}
}

function hookTouch() {
    var sx = null, sy = null, fromControl = false;
    document.addEventListener("touchstart", function (ev) {
        var t = ev.touches && ev.touches[0];
        fromControl = controlTarget(ev.target || ev.srcElement);
        if (!t || fromControl) { sx = null; return; }
        sx = t.pageX; sy = t.pageY;
    });
    document.addEventListener("touchend", function (ev) {
        var t = ev.changedTouches && ev.changedTouches[0];
        if (!t || sx === null || fromControl) { sx = null; return; }
        var dx = t.pageX - sx, dy = t.pageY - sy;
        sx = null;
        if (isNaN(dx) || isNaN(dy) || (Math.abs(dx) < 60 && Math.abs(dy) < 60)) { return; }
        if (Math.abs(dx) >= Math.abs(dy)) { pageContent(dx < 0 ? 1 : -1); } else { pageContent(dy < 0 ? 1 : -1); }
    });
}

function hookKeys() {
    document.addEventListener("keydown", function (ev) {
        var target = ev.target || ev.srcElement;
        var tag = target && target.tagName ? String(target.tagName).toLowerCase() : "";
        var code = ev.keyCode || ev.which || 0, dir = 0;
        if (tag === "input" || tag === "textarea") {
            if (code === 13 && target.id === "q") { if (ev.preventDefault) { ev.preventDefault(); } doSearch(); }
            return;
        }
        if (code === 34 || code === 39 || code === 40) { dir = 1; }
        if (code === 33 || code === 37 || code === 38) { dir = -1; }
        if (!dir) { return; }
        if (ev.preventDefault) { ev.preventDefault(); }
        pageContent(dir);
    });
}

function pollNav() {
    var xhr = new XMLHttpRequest();
    try { xhr.open("GET", "nav.json?t=" + new Date().getTime(), true); } catch (e) { return; }
    xhr.onreadystatechange = function () {
        if (xhr.readyState !== 4 || !xhr.responseText) { return; }
        var d;
        try { d = JSON.parse(xhr.responseText); } catch (e2) { return; }
        if (!d || typeof d.seq !== "number") { return; }
        if (S.navSeq < 0) { S.navSeq = d.seq; return; }
        if (d.seq === S.navSeq) { return; }
        S.navSeq = d.seq;
        if (d.dir) { pageContent(d.dir); }
    };
    try { xhr.send(null); } catch (e3) {}
}

/* ------------------------------------------------------------------ boot */

function boot() {
    hookChromeOnGo(APP_ID, "Library");
    tapOn(byId("btn-back"), goBack);
    tapOn(byId("btn-home"), goHome);
    tapOn(byId("btn-dl"), openDownloads);
    tapOn(byId("btn-settings"), function () { if (!S.ov) { openOverlay({ kind: "settings", title: "Settings" }); } });
    tapOn(byId("title"), function () { if (S.view !== "home" && !S.ov) { goHome(); } });
    tapOn(byId("overlay-close"), closeOverlay);
    tapOn(byId("overlay-back"), overlayBack);
    tapOn(byId("btn-prev-page"), function () { textPage(-1); });
    tapOn(byId("btn-next-page"), function () { textPage(1); });
    tapOn(byId("btn-fs-"), function () { changeFont(-1); });
    tapOn(byId("btn-fs+"), function () { changeFont(1); });
    tapOn(byId("busy"), function () { cmd("cancel"); S.wait = null; setBusy(false); });
    tapDelegate(byId("tabs"), function (act, n) { listAct(act, n); });
    tapDelegate(byId("pager"), function (act, n) { listAct(act, n); });
    tapDelegate(byId("screen"), function (act, n) {
        if (S.view === "home") { homeAct(act); }
        else if (S.view === "srchome") { srcHomeAct(act); }
        else if (S.view === "book") { bookAct(act); }
        else if (S.view === "downloads") { dlAct(act, n); }
        else { listAct(act, n); }
    });
    tapDelegate(byId("overlay-body"), overlayAct);
    tapDelegate(byId("scrollbar"), function (act) { if (act === "sc:up") { scrollMove(-1); } else if (act === "sc:down") { scrollMove(1); } });
    tapDelegate(byId("ov-scrollbar"), function (act) { if (act === "sc:up") { scrollMove(-1); } else if (act === "sc:down") { scrollMove(1); } });
    var wrapNames = ["renderHome", "renderSrcHome", "renderListScreen", "renderBook", "renderDownloads"], wi;
    for (wi = 0; wi < wrapNames.length; wi++) {
        (function (nm) { var orig = window[nm]; window[nm] = function () { var r = orig.apply(this, arguments); scheduleFit(); return r; }; })(wrapNames[wi]);
    }
    hookGestures();
    hookTouch();
    hookKeys();

    render();
    loadSettingsFile();
    pollStatus();
    setInterval(pollStatus, 1500);
    setInterval(coverRetry, 2500);
    setInterval(pollOpen, 2000);
    pollNav();
    setInterval(pollNav, 250);
    setTimeout(function () { cmd("touch"); }, 300);
}

document.addEventListener("DOMContentLoaded", boot);
