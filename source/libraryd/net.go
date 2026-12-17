package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	msgBlocked = "This Z-library server is refusing automated access. Try a different server (Z-Library link > Auto-discover)."
	msgDNS     = "Could not find the server address. Check Wi-Fi, or pick another server."
	maxBody    = 25 << 20
)

// Error codes the page reacts to: dns, blocked, net, timeout, auth, limit, api.
type apiErr struct{ Msg, Code string }

func (e *apiErr) Error() string { return e.Msg }

func newErr(code, msg string) *apiErr { return &apiErr{Msg: msg, Code: code} }

type httpResp struct {
	Status int
	Body   []byte
	Header http.Header
	Err    *apiErr
}

type reqOpts struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    string
	Block   time.Duration // no response headers within this long = stalled
	Total   time.Duration // whole request, 0 = none
}

func caPool(extra string) *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	for _, p := range []string{extra, "/etc/ssl/certs/ca-certificates.crt", "/etc/ssl/ca-bundle.pem",
		"/etc/pki/tls/certs/ca-bundle.crt", "/etc/ssl/cert.pem", "/usr/share/ca-certificates/ca-certificates.crt"} {
		if p == "" {
			continue
		}
		if b, err := os.ReadFile(p); err == nil {
			pool.AppendCertsFromPEM(b)
		}
	}
	return pool
}

func newClient(caFile string, insecure bool) *http.Client {
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{RootCAs: caPool(caFile), InsecureSkipVerify: insecure},
		TLSHandshakeTimeout: 20 * time.Second,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
	}
	return &http.Client{
		Transport:     tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func classify(err error, fired bool) *apiErr {
	s := err.Error()
	low := strings.ToLower(s)
	switch {
	case fired || errors.Is(err, context.DeadlineExceeded) || strings.Contains(low, "timeout") || strings.Contains(low, "deadline"):
		return newErr("timeout", "The server did not answer in time. Try again, or raise the timeouts in Settings.")
	case errors.Is(err, context.Canceled):
		return newErr("cancelled", "Cancelled.")
	case strings.Contains(low, "no such host") || strings.Contains(low, "lookup "):
		return newErr("dns", msgDNS)
	}
	if i := strings.LastIndex(s, ": "); i >= 0 && len(s) > 90 {
		s = s[i+2:]
	}
	return newErr("net", s)
}

// rawDo performs one request without following redirects.
func (a *App) rawDo(ctx context.Context, o reqOpts) httpResp {
	var rd io.Reader
	if o.Body != "" {
		rd = strings.NewReader(o.Body)
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var fired int32
	var blockTimer, totalTimer *time.Timer
	if o.Block > 0 {
		blockTimer = time.AfterFunc(o.Block, func() { atomic.StoreInt32(&fired, 1); cancel() })
	}
	if o.Total > 0 {
		totalTimer = time.AfterFunc(o.Total, func() { atomic.StoreInt32(&fired, 1); cancel() })
		defer totalTimer.Stop()
	}
	method := o.Method
	if method == "" {
		method = "GET"
	}
	req, err := http.NewRequestWithContext(cctx, method, o.URL, rd)
	if err != nil {
		return httpResp{Err: newErr("net", err.Error())}
	}
	req.Header.Set("User-Agent", a.userAgent())
	for k, v := range o.Headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := a.client().Do(req)
	if blockTimer != nil {
		blockTimer.Stop()
	}
	if err != nil {
		return httpResp{Err: classify(err, atomic.LoadInt32(&fired) == 1)}
	}
	defer resp.Body.Close()
	b, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if rerr != nil && len(b) == 0 {
		return httpResp{Status: resp.StatusCode, Header: resp.Header, Err: classify(rerr, atomic.LoadInt32(&fired) == 1)}
	}
	return httpResp{Status: resp.StatusCode, Body: b, Header: resp.Header}
}

type httpClientHolder struct {
	mu sync.Mutex
	c  *http.Client
}

func (h *httpClientHolder) set(c *http.Client) { h.mu.Lock(); h.c = c; h.mu.Unlock() }
func (h *httpClientHolder) get() *http.Client  { h.mu.Lock(); defer h.mu.Unlock(); return h.c }
func (a *App) client() *http.Client            { return a.httpc.get() }

func isRedirect(c int) bool { return c == 301 || c == 302 || c == 303 || c == 307 || c == 308 }

func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func resolveURL(base, loc string) string {
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	l, err := url.Parse(loc)
	if err != nil {
		return ""
	}
	return b.ResolveReference(l).String()
}

var challengeMarkers = []string{"just a moment", "cf-chl", "challenge-platform", "ddos-guard", "diamwall",
	"checking your browser", "attention required", "enable javascript and cookies"}

func looksLikeChallenge(b []byte) bool {
	n := len(b)
	if n > 6000 {
		n = 6000
	}
	low := strings.ToLower(string(b[:n]))
	if !strings.Contains(low, "<html") && !strings.Contains(low, "<!doctype") {
		return false
	}
	for _, m := range challengeMarkers {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// call sends a request to <base><path>, following a mirror move (redirect to another origin) once.
func (a *App) call(ctx context.Context, method, path string, headers map[string]string, body string, block, total time.Duration) httpResp {
	for hop := 0; hop < 4; hop++ {
		base := a.baseURL()
		if base == "" {
			return httpResp{Err: newErr("net", "No server address is set. Open Z-Library link and pick a server.")}
		}
		u := base + path
		r := a.rawDo(ctx, reqOpts{Method: method, URL: u, Headers: headers, Body: body, Block: block, Total: total})
		if r.Err != nil {
			return r
		}
		if isRedirect(r.Status) {
			nu := resolveURL(u, r.Header.Get("Location"))
			if nu == "" {
				return httpResp{Status: r.Status, Err: newErr("net", "Bad redirect from server")}
			}
			if originOf(nu) != originOf(u) && originOf(nu) != "" {
				a.setRealBase(originOf(nu))
				continue
			}
			if p, err := url.Parse(nu); err == nil {
				path = p.RequestURI()
				continue
			}
		}
		if looksLikeChallenge(r.Body) {
			a.markBlocked(base)
			r.Err = newErr("blocked", msgBlocked)
		}
		return r
	}
	return httpResp{Err: newErr("net", "Too many redirects")}
}

func decodeJSON(b []byte) (map[string]any, bool) {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// errMessage digs the server's own wording out of a JSON body.
func errMessage(d map[string]any) string {
	if d == nil {
		return ""
	}
	if e, ok := d["error"]; ok {
		if m := asMap(e); m != nil {
			if s := str(m["message"]); s != "" {
				return s
			}
		}
		if s := str(e); s != "" {
			return s
		}
	}
	if r := asMap(d["response"]); r != nil {
		if s := str(r["message"]); s != "" {
			return s
		}
	}
	if l := asList(d["errors"]); len(l) > 0 {
		if m := asMap(l[0]); m != nil {
			if s := str(m["message"]); s != "" {
				return s
			}
		}
		if s := str(l[0]); s != "" {
			return s
		}
	}
	return str(d["message"])
}

func isAuthMsg(m string) bool {
	return strings.Contains(m, "Please login") || strings.Contains(m, "Incorrect email or password")
}
func isRateLimited(m string) bool { return strings.Contains(m, "Too many logins") }
