package media

import (
	"bytes"
	"mime"
	"net/http"
	"path"
	"slices"
	"sort"
	"strings"
)

// AllowedTypes is the content-type whitelist (decided by sniffing the
// first bytes, never by the client-declared type) and the file extension
// used for download names.
var AllowedTypes = map[string]string{
	"image/jpeg":      "jpg",
	"image/png":       "png",
	"image/gif":       "gif",
	"image/webp":      "webp",
	"video/mp4":       "mp4",
	"video/quicktime": "mov",
	"video/3gpp":      "3gp",
	"video/webm":      "webm",
	"audio/mpeg":      "mp3",
	"audio/wav":       "wav",
	"audio/ogg":       "ogg",
	"audio/aac":       "aac",
	"audio/amr":       "amr",
}

// extraExtensions are further file extensions accepted for a whitelisted
// type besides its canonical one in AllowedTypes (e.g. ".jpeg" photos).
// Together with AllowedTypes this is the single source for GET /media/limits
// (the UI's file picker and pre-check) and for extension-like declarations.
var extraExtensions = map[string][]string{
	"image/jpeg":      {"jpeg", "jpe"},
	"video/quicktime": {"qt"},
	"video/3gpp":      {"3gpp"},
}

// AcceptedExtensions returns every accepted file extension, sorted.
func AcceptedExtensions() []string {
	out := make([]string, 0, len(AllowedTypes)+4)
	for ct, ext := range AllowedTypes {
		out = append(out, ext)
		out = append(out, extraExtensions[ct]...)
	}
	sort.Strings(out)
	return out
}

// aliases normalise declared types to the canonical whitelist names.
var aliases = map[string]string{
	"image/jpg": "image/jpeg", "image/pjpeg": "image/jpeg", "audio/mp3": "audio/mpeg", "audio/x-wav": "audio/wav",
	"audio/wave": "audio/wav", "audio/vnd.wave": "audio/wav", "application/ogg": "audio/ogg", "audio/x-aac": "audio/aac",
	"audio/aacp": "audio/aac", "video/3gp": "video/3gpp", "audio/3gpp": "video/3gpp",
}

// Canonical normalises a declared content type (parameters dropped).
func Canonical(ct string) string {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(ct))
	}
	if a, ok := aliases[mt]; ok {
		return a
	}
	return mt
}

// Sniff detects the content type of head (the first bytes, up to 512) and
// returns "" for anything outside the whitelist.
func Sniff(head []byte) string {
	if ct := sniffContainers(head); ct != "" {
		return ct
	}
	ct := Canonical(http.DetectContentType(head))
	if _, ok := AllowedTypes[ct]; ok {
		return ct
	}
	return ""
}

func sniffContainers(b []byte) string {
	switch {
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		brand := string(b[8:12])
		switch {
		case brand == "qt  ":
			return "video/quicktime"
		case strings.HasPrefix(brand, "3g"):
			return "video/3gpp"
		case strings.HasPrefix(brand, "M4A"):
			return "" // audio-only MPEG-4 is not whitelisted
		}
		return "video/mp4"
	case bytes.HasPrefix(b, []byte("#!AMR")):
		return "audio/amr"
	case len(b) >= 2 && b[0] == 0xFF && (b[1]&0xF6) == 0xF0:
		return "audio/aac" // ADTS sync word, layer 0
	case len(b) >= 3 && bytes.HasPrefix(b, []byte("ID3")):
		return "audio/mpeg"
	case len(b) >= 2 && b[0] == 0xFF && (b[1]&0xE0) == 0xE0 && (b[1]&0x06) != 0:
		return "audio/mpeg" // MPEG audio frame sync, layer I-III
	}
	return ""
}

// Compatible reports whether a client/decoder-declared type agrees with
// the sniffed type. Empty, generic and extension-like declarations are
// accepted; a different specific media type is a mismatch.
func Compatible(declared, sniffed string) bool {
	d := Canonical(declared)
	switch d {
	case "", "application/octet-stream", "binary/octet-stream":
		return true
	}
	if !strings.Contains(d, "/") { // decoders sometimes pass an extension ("jpg")
		return extType(d) == "" || extType(d) == sniffed
	}
	return d == sniffed
}

func extType(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	for ct, e := range AllowedTypes {
		if e == ext || slices.Contains(extraExtensions[ct], ext) {
			return ct
		}
	}
	return ""
}

// SafeName returns a display/download name: base name only, control and
// quote characters removed, bounded length, extension matching the type.
func SafeName(name, contentType string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == '"' || r == '/' || r == '\\' {
			continue
		}
		b.WriteRune(r)
	}
	name = strings.TrimSpace(b.String())
	if name == "." || name == ".." {
		name = ""
	}
	ext := AllowedTypes[contentType]
	base := strings.TrimSuffix(name, path.Ext(name))
	if base == "" {
		base = "media"
	}
	if r := []rune(base); len(r) > 200 {
		base = string(r[:200])
	}
	if ext == "" {
		return base
	}
	return base + "." + ext
}
