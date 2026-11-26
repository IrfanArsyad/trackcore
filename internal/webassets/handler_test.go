package webassets

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func gz(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Bytes()
}

func testFS(t *testing.T) fstest.MapFS {
	return fstest.MapFS{
		"index.html":                   {Data: []byte(`<!doctype html><div id="app"></div><script type="module" src="/assets/index-AbC123xY.js"></script>`)},
		"assets/index-AbC123xY.js":     {Data: []byte(`console.log("app")`)},
		"assets/index-AbC123xY.js.gz":  {Data: gz(t, `console.log("app")`)},
		"assets/maplibre-Zz9_8yY7.css": {Data: []byte(`.maplibregl-map{}`)},
		"favicon.svg":                  {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
		"robots.txt":                   {Data: []byte("User-agent: *\n")},
		".gitkeep":                     {Data: nil},
	}
}

func get(h http.Handler, method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestSPAFallbackAndIndexHeaders(t *testing.T) {
	h := Handler(testFS(t), Options{Origins: []string{"https://tile.openstreetmap.org"}})
	for _, p := range []string{"/", "/index.html", "/map", "/reports/trips", "/devices/123e4567-e89b-12d3-a456-426614174000"} {
		w := get(h, http.MethodGet, p, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `id="app"`) {
			t.Fatalf("%s: want index, got %d %q", p, w.Code, w.Body.String())
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("%s: content type %q", p, ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("%s: index must be revalidated, got %q", p, cc)
		}
		csp := w.Header().Get("Content-Security-Policy")
		for _, want := range []string{"script-src 'self'", "worker-src 'self' blob:", "frame-ancestors 'none'",
			"connect-src 'self' https://tile.openstreetmap.org", "img-src 'self' data: blob: https://tile.openstreetmap.org", "object-src 'none'"} {
			if !strings.Contains(csp, want) {
				t.Fatalf("%s: CSP %q missing %q", p, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
			t.Fatalf("CSP must not allow inline/eval scripts: %q", csp)
		}
	}
}

func TestHashedAssetsImmutableAndPrecompressed(t *testing.T) {
	h := Handler(testFS(t), Options{})
	w := get(h, http.MethodGet, "/assets/index-AbC123xY.js", nil)
	if w.Code != 200 || w.Body.String() != `console.log("app")` {
		t.Fatalf("asset: %d %q", w.Code, w.Body.String())
	}
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("hashed asset cache: %q", cc)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/javascript; charset=utf-8" {
		t.Fatalf("js content type %q", ct)
	}
	if w.Header().Get("Vary") != "Accept-Encoding" || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("uncompressed variant headers: %v", w.Header())
	}
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	// conditional request
	w = get(h, http.MethodGet, "/assets/index-AbC123xY.js", map[string]string{"If-None-Match": etag})
	if w.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: want 304, got %d", w.Code)
	}
	// gzip variant
	w = get(h, http.MethodGet, "/assets/index-AbC123xY.js", map[string]string{"Accept-Encoding": "br;q=0, gzip"})
	if w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("want gzip variant, headers %v", w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(zr)
	if string(body) != `console.log("app")` || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("gzip body %q type %q", body, w.Header().Get("Content-Type"))
	}
	// gzip explicitly refused
	w = get(h, http.MethodGet, "/assets/index-AbC123xY.js", map[string]string{"Accept-Encoding": "gzip;q=0"})
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzip;q=0 must not be honoured")
	}
	// unhashed public file: revalidate
	w = get(h, http.MethodGet, "/favicon.svg", nil)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("favicon: %d %v", w.Code, w.Header())
	}
	// Range support (ServeContent)
	w = get(h, http.MethodGet, "/robots.txt", map[string]string{"Range": "bytes=0-3"})
	if w.Code != http.StatusPartialContent || w.Body.String() != "User" {
		t.Fatalf("range: %d %q", w.Code, w.Body.String())
	}
}

func TestReservedPrefixesAndMissingAssets(t *testing.T) {
	h := Handler(testFS(t), Options{})
	for _, p := range []string{"/api", "/api/v1/nope", "/api/positions", "/ws/v1/tracking", "/metrics", "/healthz", "/readyz"} {
		w := get(h, http.MethodGet, p, nil)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: want 404, got %d", p, w.Code)
		}
		var env struct {
			Error struct{ Code string } `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.Error.Code != "not_found" {
			t.Fatalf("%s: want JSON error envelope, got %q", p, w.Body.String())
		}
	}
	// prefix match must be on path segments
	if w := get(h, http.MethodGet, "/apis-overview", nil); w.Code != 200 {
		t.Fatalf("/apis-overview should be a client route, got %d", w.Code)
	}
	for _, p := range []string{"/assets/missing-12345678.js", "/nope.css", "/.gitkeep", "/assets/../.gitkeep"} {
		w := get(h, http.MethodGet, p, nil)
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), `id="app"`) {
			t.Fatalf("%s: want plain 404, got %d %q", p, w.Code, w.Body.String())
		}
	}
	// traversal is cleaned to the root and never escapes the FS
	if w := get(h, http.MethodGet, "/../../etc/passwd", nil); strings.Contains(w.Body.String(), "root:") || !strings.Contains(w.Body.String(), `id="app"`) {
		t.Fatalf("traversal must resolve inside the FS (client route): got %d %q", w.Code, w.Body.String())
	}
	if w := get(h, http.MethodPost, "/map", nil); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST: got %d", w.Code)
	}
	if w := get(h, http.MethodHead, "/map", nil); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatalf("HEAD: %d len %d", w.Code, w.Body.Len())
	}
}

func TestPlaceholderWhenUINotBuilt(t *testing.T) {
	empty := fstest.MapFS{".gitkeep": {Data: nil}}
	st := Status(empty)
	if st.Present || !st.Placeholder || st.Files != 0 {
		t.Fatalf("status %+v", st)
	}
	h := Handler(empty, Options{})
	w := get(h, http.MethodGet, "/map", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "built without the web UI") {
		t.Fatalf("placeholder: %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("placeholder must carry CSP")
	}
	real := Status(testFS(t))
	if !real.Present || real.Placeholder || real.Files != 6 {
		t.Fatalf("real status %+v", real)
	}
}

func TestEmbeddedBuildServes(t *testing.T) {
	// Works with the committed placeholder and with a real Vite build.
	st := Status(FS())
	if st.Present {
		w := get(Handler(FS(), Options{}), http.MethodGet, "/", nil)
		if w.Code != 200 || !strings.Contains(strings.ToLower(w.Body.String()), "<html") {
			t.Fatalf("embedded index: %d", w.Code)
		}
	}
}

func TestOriginOfAndCSPSanitising(t *testing.T) {
	cases := map[string]string{
		"https://tile.openstreetmap.org/{z}/{x}/{y}.png":  "https://tile.openstreetmap.org",
		"https://{s}.tile.example.org/{z}/{x}/{y}.png":    "https://*.tile.example.org",
		"http://tiles.local:8080/styles/basic/style.json": "http://tiles.local:8080",
		"HTTPS://Tiles.Example.COM/x":                     "https://tiles.example.com",
	}
	for in, want := range cases {
		got, err := OriginOf(in)
		if err != nil || got != want {
			t.Fatalf("OriginOf(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "/tiles/{z}/{x}/{y}.png", "ftp://x.org/a", "https://user@evil.org/", "https://{z}.org/"} {
		if _, err := OriginOf(bad); err == nil {
			t.Fatalf("OriginOf(%q) should fail", bad)
		}
	}
	csp := ContentSecurityPolicy([]string{"https://ok.example.org", "https://evil.org; script-src *", "javascript:alert(1)", "https://ok.example.org/"})
	if strings.Contains(csp, "evil") || strings.Contains(csp, "javascript") || strings.Count(csp, "https://ok.example.org") != 2 {
		t.Fatalf("CSP not sanitised: %q", csp)
	}
}

func TestDynamicOriginsCached(t *testing.T) {
	now := time.Unix(0, 0)
	calls := 0
	h := Handler(testFS(t), Options{Now: func() time.Time { return now }, DynamicOrigins: func() []string {
		calls++
		if calls == 1 {
			return []string{"https://a.example.org"}
		}
		return []string{"https://b.example.org"}
	}})
	csp1 := get(h, http.MethodGet, "/", nil).Header().Get("Content-Security-Policy")
	csp2 := get(h, http.MethodGet, "/", nil).Header().Get("Content-Security-Policy")
	if calls != 1 || csp1 != csp2 || !strings.Contains(csp1, "https://a.example.org") {
		t.Fatalf("cache: calls=%d %q", calls, csp1)
	}
	now = now.Add(2 * time.Minute)
	csp3 := get(h, http.MethodGet, "/", nil).Header().Get("Content-Security-Policy")
	if !strings.Contains(csp3, "https://b.example.org") {
		t.Fatalf("refresh: %q", csp3)
	}
}

func TestImmutable(t *testing.T) {
	for name, want := range map[string]bool{
		"assets/anything.js": true, "index-AbC123xY.js": true, "chunk.Zz9_8yY7.css": true,
		"favicon.svg": false, "index.html": false, "robots.txt": false, "manifest.webmanifest": false,
	} {
		if got := Immutable(name); got != want {
			t.Fatalf("Immutable(%q) = %v", name, got)
		}
	}
}
