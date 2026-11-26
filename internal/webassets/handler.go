package webassets

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"trackcore/internal/core/httpx"
)

// DefaultReservedPrefixes are server routes that must never be answered
// with the SPA index.html: unknown API/WebSocket/metrics paths get a JSON
// 404 so clients do not try to parse HTML.
var DefaultReservedPrefixes = []string{"/api", "/ws", "/metrics", "/healthz", "/readyz"}

// Options configure the SPA handler.
type Options struct {
	// ReservedPrefixes overrides DefaultReservedPrefixes when non-nil.
	ReservedPrefixes []string
	// Origins are extra origins (scheme://host[:port], wildcards like
	// https://*.tile.example.org allowed) the UI may fetch from: map tile,
	// style, glyph and sprite servers. Added to connect-src and img-src.
	Origins []string
	// DynamicOrigins, when set, is evaluated (cached for one minute) and
	// merged with Origins, so runtime map settings can extend the CSP.
	DynamicOrigins func() []string
	// CSP replaces the generated Content-Security-Policy entirely.
	CSP string
	// Now is used for the origin cache (tests).
	Now func() time.Time
}

// Handler serves the embedded single-page application from fsys:
//
//   - existing files are served with http.ServeContent (Range, ETag,
//     If-None-Match); content-hashed build outputs (Vite assets/ directory
//     or name-<hash>.ext) get `Cache-Control: public, max-age=31536000,
//     immutable`, everything else is revalidated on each use;
//   - precompressed siblings (<file>.br, <file>.gz) are served when the
//     client accepts that encoding;
//   - paths without a file extension fall back to index.html so client-side
//     routes (/map, /reports/trips, …) work on reload;
//   - reserved server prefixes (/api, /ws, /metrics, /healthz, /readyz)
//     and missing files with an extension return 404 instead of HTML;
//   - HTML responses carry a CSP suitable for MapLibre (blob: workers,
//     configured tile origins) and frame-ancestors 'none'.
func Handler(fsys fs.FS, o Options) http.Handler {
	if o.ReservedPrefixes == nil {
		o.ReservedPrefixes = DefaultReservedPrefixes
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &spa{fs: fsys, o: o, etags: map[string]string{}}
}

type spa struct {
	fs fs.FS
	o  Options

	mu    sync.Mutex
	etags map[string]string

	cspMu  sync.Mutex
	csp    string
	cspExp time.Time
}

func (s *spa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		httpx.WriteError(w, r, &httpx.Error{Status: http.StatusMethodNotAllowed, Code: "method_not_allowed", Message: "method not allowed"})
		return
	}
	upath := r.URL.Path
	if !strings.HasPrefix(upath, "/") {
		upath = "/" + upath
	}
	if s.reserved(upath) {
		httpx.WriteError(w, r, httpx.NotFound("route"))
		return
	}
	name := strings.TrimPrefix(path.Clean(upath), "/")
	if name == "" || name == "." || name == "index.html" {
		s.serveIndex(w, r)
		return
	}
	if hiddenSegment(name) {
		http.NotFound(w, r)
		return
	}
	if fi, err := fs.Stat(s.fs, name); err == nil && fi.Mode().IsRegular() {
		s.serveFile(w, r, name)
		return
	}
	if ext := path.Ext(name); ext != "" && ext != ".html" {
		// A missing asset (e.g. a stale chunk after an upgrade) must not be
		// answered with HTML: the browser would report a MIME error and
		// immutable caches could keep the wrong body.
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	s.serveIndex(w, r)
}

func (s *spa) reserved(p string) bool {
	for _, pre := range s.o.ReservedPrefixes {
		if p == pre || strings.HasPrefix(p, strings.TrimSuffix(pre, "/")+"/") {
			return true
		}
	}
	return false
}

func hiddenSegment(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") && seg != ".well-known" {
			return true
		}
	}
	return false
}

var hashedName = regexp.MustCompile(`[.-][A-Za-z0-9_-]{8,}\.[A-Za-z0-9]+$`)

// Immutable reports whether a build output is content-addressed and may
// be cached forever.
func Immutable(name string) bool {
	return strings.HasPrefix(name, "assets/") || hashedName.MatchString(path.Base(name))
}

func contentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".json", ".map":
		return "application/json"
	case ".webmanifest":
		return "application/manifest+json"
	case ".svg":
		return "image/svg+xml"
	case ".wasm":
		return "application/wasm"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".pbf":
		return "application/x-protobuf"
	}
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// acceptsEncoding reports whether Accept-Encoding allows enc (q > 0).
func acceptsEncoding(r *http.Request, enc string) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), enc) {
			continue
		}
		for _, f := range fields[1:] {
			f = strings.ReplaceAll(strings.TrimSpace(f), " ", "")
			if f == "q=0" || f == "q=0.0" || f == "q=0.00" || f == "q=0.000" {
				return false
			}
		}
		return true
	}
	return false
}

func (s *spa) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", contentType(name))
	if Immutable(name) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	served, encoding := name, ""
	for _, c := range []struct{ enc, ext string }{{"br", ".br"}, {"gzip", ".gz"}} {
		if acceptsEncoding(r, c.enc) {
			if fi, err := fs.Stat(s.fs, name+c.ext); err == nil && fi.Mode().IsRegular() {
				served, encoding = name+c.ext, c.enc
				break
			}
		}
	}
	if s.hasCompressed(name) {
		h.Add("Vary", "Accept-Encoding")
	}
	if encoding != "" {
		h.Set("Content-Encoding", encoding)
	}
	s.serveContent(w, r, served)
}

func (s *spa) hasCompressed(name string) bool {
	for _, ext := range []string{".br", ".gz"} {
		if _, err := fs.Stat(s.fs, name+ext); err == nil {
			return true
		}
	}
	return false
}

func (s *spa) serveContent(w http.ResponseWriter, r *http.Request, name string) {
	f, err := s.fs.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	rs, ok := f.(io.ReadSeeker)
	if !ok {
		b, err := io.ReadAll(f)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		rs = strings.NewReader(string(b))
	}
	if tag, err := s.etag(name); err == nil {
		w.Header().Set("ETag", tag)
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Embedded files have no modification time; ETag drives revalidation.
	http.ServeContent(w, r, path.Base(name), time.Time{}, rs)
}

func (s *spa) etag(name string) (string, error) {
	s.mu.Lock()
	tag, ok := s.etags[name]
	s.mu.Unlock()
	if ok {
		return tag, nil
	}
	f, err := s.fs.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	hsum := sha256.New()
	if _, err := io.Copy(hsum, f); err != nil {
		return "", err
	}
	tag = `"` + hex.EncodeToString(hsum.Sum(nil)[:12]) + `"`
	s.mu.Lock()
	s.etags[name] = tag
	s.mu.Unlock()
	return tag, nil
}

func (s *spa) serveIndex(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", s.policy())
	if _, err := fs.Stat(s.fs, "index.html"); err != nil {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		_, _ = io.WriteString(w, placeholderHTML)
		return
	}
	s.serveContent(w, r, "index.html")
}

func (s *spa) policy() string {
	if s.o.CSP != "" {
		return s.o.CSP
	}
	if s.o.DynamicOrigins == nil {
		s.cspMu.Lock()
		defer s.cspMu.Unlock()
		if s.csp == "" {
			s.csp = ContentSecurityPolicy(s.o.Origins)
		}
		return s.csp
	}
	now := s.o.Now()
	s.cspMu.Lock()
	defer s.cspMu.Unlock()
	if s.csp == "" || now.After(s.cspExp) {
		s.csp = ContentSecurityPolicy(append(append([]string{}, s.o.Origins...), s.o.DynamicOrigins()...))
		s.cspExp = now.Add(time.Minute)
	}
	return s.csp
}

// originToken accepts scheme://host[:port] with an optional leading "*."
// wildcard label and rejects anything that could inject CSP syntax.
var originToken = regexp.MustCompile(`^https?://(\*\.)?[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)

// ContentSecurityPolicy builds the UI policy. Scripts are same-origin only
// (no inline/eval); MapLibre needs blob: workers and fetches tiles, styles,
// glyphs and sprites from the configured origins; the tracking WebSocket
// is same-origin ('self' covers ws:/wss: to the same host in CSP Level 3).
// style-src allows inline styles because MapLibre, ECharts and Vue
// transitions set style attributes.
func ContentSecurityPolicy(origins []string) string {
	set := map[string]bool{}
	for _, o := range origins {
		o = strings.TrimRight(strings.TrimSpace(o), "/")
		if originToken.MatchString(o) {
			set[o] = true
		}
	}
	extra := make([]string, 0, len(set))
	for o := range set {
		extra = append(extra, o)
	}
	sort.Strings(extra)
	ext := ""
	if len(extra) > 0 {
		ext = " " + strings.Join(extra, " ")
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob:" + ext,
		"font-src 'self' data:",
		"connect-src 'self'" + ext,
		"worker-src 'self' blob:",
		"child-src 'self' blob:",
		"media-src 'self' blob:",
		"manifest-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

// ErrNoOrigin is returned for URL templates without a usable origin.
var ErrNoOrigin = errors.New("webassets: no origin in URL template")

// OriginOf derives the CSP origin of a tile/style URL template, e.g.
// "https://{s}.tile.example.org/{z}/{x}/{y}.png" → "https://*.tile.example.org".
// Relative (same-origin) URLs return ErrNoOrigin.
func OriginOf(template string) (string, error) {
	t := strings.TrimSpace(template)
	i := strings.Index(t, "://")
	if i <= 0 {
		return "", ErrNoOrigin
	}
	scheme := strings.ToLower(t[:i])
	if scheme != "http" && scheme != "https" {
		return "", ErrNoOrigin
	}
	authority := t[i+3:]
	if j := strings.IndexAny(authority, "/?#"); j >= 0 {
		authority = authority[:j]
	}
	wildcard := false
	if m := subdomainPlaceholder.FindString(authority); m != "" {
		wildcard, authority = true, authority[len(m):]
	}
	if strings.ContainsAny(authority, "{}@") {
		return "", ErrNoOrigin
	}
	u, err := url.Parse(scheme + "://" + authority)
	if err != nil || u.Host == "" {
		return "", ErrNoOrigin
	}
	origin := scheme + "://" + strings.ToLower(u.Host)
	if wildcard {
		// never widen to a whole TLD ("https://*.org")
		if !strings.Contains(u.Hostname(), ".") {
			return "", ErrNoOrigin
		}
		origin = scheme + "://*." + strings.ToLower(u.Host)
	}
	if !originToken.MatchString(origin) {
		return "", ErrNoOrigin
	}
	return origin, nil
}

var subdomainPlaceholder = regexp.MustCompile(`^\{[a-z0-9-]+\}\.`)
