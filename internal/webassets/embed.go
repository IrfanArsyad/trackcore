// Package webassets embeds the production build of the Vue UI (web/) and
// serves it as a single-page application from the Go binary (TC-30-001).
//
// The Vite build writes straight into internal/webassets/dist
// (web/vite.config.ts: build.outDir) and empties that directory first, so
// the embed pattern must tolerate any content: `all:dist` also matches the
// committed dist/.gitkeep, which keeps `go build` working on a fresh clone
// before the UI was built. When dist contains no index.html the handler
// serves a built-in placeholder page (see placeholderHTML) instead of
// failing, and Status reports that the UI is missing.
package webassets

import (
	"bytes"
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// FS returns the embedded UI build rooted at dist/.
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil { // impossible: "dist" is a valid, embedded path
		panic(err)
	}
	return sub
}

// BuildStatus describes the embedded UI build.
type BuildStatus struct {
	// Present is true when dist/index.html exists.
	Present bool `json:"present"`
	// Placeholder is true when index.html is the committed placeholder
	// (or missing) rather than a real Vite build.
	Placeholder bool `json:"placeholder"`
	// Files counts embedded regular files (excluding .gitkeep).
	Files int `json:"files"`
}

// placeholderMarker identifies the committed placeholder index.html.
const placeholderMarker = "trackcore-ui-placeholder"

// Status inspects fsys (normally FS()).
func Status(fsys fs.FS) BuildStatus {
	var st BuildStatus
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && d.Name() != ".gitkeep" {
			st.Files++
		}
		return nil
	})
	b, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		st.Placeholder = true
		return st
	}
	st.Present = true
	st.Placeholder = containsMarker(b)
	return st
}

func containsMarker(b []byte) bool { return bytes.Contains(b, []byte(placeholderMarker)) }

// placeholderHTML is served when the binary was built without the UI.
const placeholderHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="` + placeholderMarker + `" content="builtin">
<title>TrackCore</title>
<style>body{font-family:system-ui,sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem;color:#222}code{background:#f2f2f2;padding:.1rem .3rem;border-radius:.2rem}</style>
</head>
<body>
<h1>TrackCore</h1>
<p>The server is running, but this binary was built without the web UI.</p>
<p>Build it with <code>make build</code> (runs <code>npm run build</code> in <code>web/</code> before <code>go build</code>) or use the Docker image.</p>
<p>The API is available under <code>/api/v1</code>; health under <code>/healthz</code>.</p>
</body>
</html>
`
