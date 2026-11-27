package media

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), bytes.Repeat([]byte{1}, 100)...)
	jpegBytes = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0}, bytes.Repeat([]byte{7}, 2000)...)
	mp4Bytes  = append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0}, bytes.Repeat([]byte{2}, 64)...)
)

// TC-25-001: content sniffing whitelist and declared-type agreement.
func TestSniffWhitelist(t *testing.T) {
	cases := map[string][]byte{
		"image/png":       pngBytes,
		"image/jpeg":      jpegBytes,
		"image/gif":       []byte("GIF89a\x01\x00\x01\x00"),
		"image/webp":      []byte("RIFF\x10\x00\x00\x00WEBPVP8 "),
		"video/mp4":       mp4Bytes,
		"video/quicktime": []byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"),
		"video/3gpp":      []byte("\x00\x00\x00\x14ftyp3gp4\x00\x00\x00\x00"),
		"video/webm":      []byte("\x1a\x45\xdf\xa3\x01\x00\x00\x00\x00\x00\x00\x1f\x42\x86\x81\x01webm"),
		"audio/mpeg":      []byte("ID3\x03\x00\x00\x00\x00\x00\x00"),
		"audio/wav":       []byte("RIFF\x24\x00\x00\x00WAVEfmt "),
		"audio/ogg":       []byte("OggS\x00\x02\x00\x00"),
		"audio/aac":       []byte{0xFF, 0xF1, 0x50, 0x80, 0x02, 0x1F, 0xFC},
		"audio/amr":       []byte("#!AMR\n\x3c"),
	}
	for want, b := range cases {
		if got := Sniff(b); got != want {
			t.Errorf("Sniff(%s)=%q", want, got)
		}
	}
	for name, b := range map[string][]byte{
		"html": []byte("<!DOCTYPE html><script>alert(1)</script>"), "svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`),
		"pdf": []byte("%PDF-1.7"), "exe": []byte("MZ\x90\x00"), "text": []byte("hello"), "zip": []byte("PK\x03\x04"),
		"m4a": []byte("\x00\x00\x00\x14ftypM4A \x00\x00\x00\x00"),
	} {
		if got := Sniff(b); got != "" {
			t.Errorf("%s sniffed as %q", name, got)
		}
	}
	if !Compatible("image/jpg", "image/jpeg") || !Compatible("", "image/png") || !Compatible("application/octet-stream", "video/mp4") ||
		!Compatible("jpg", "image/jpeg") || !Compatible("jpeg", "image/jpeg") || !Compatible(".JPEG", "image/jpeg") || !Compatible("image/png; charset=binary", "image/png") {
		t.Fatal("compatible declarations rejected")
	}
	if Compatible("image/png", "image/jpeg") || Compatible("text/html", "image/png") || Compatible("png", "image/jpeg") {
		t.Fatal("mismatch accepted")
	}
}

func TestSafeName(t *testing.T) {
	cases := map[[2]string]string{
		{"../../etc/passwd", "image/png"}:    "passwd.png",
		{`C:\x\photo.JPG`, "image/jpeg"}:     "photo.jpg",
		{"a\"b\r\nc.exe", "image/png"}:       "abc.png",
		{"", "video/mp4"}:                    "media.mp4",
		{"..", "audio/aac"}:                  "media.aac",
		{"clip.mp4.html", "video/quicktime"}: "clip.mp4.mov",
	}
	for in, want := range cases {
		if got := SafeName(in[0], in[1]); got != want {
			t.Errorf("SafeName(%q)=%q want %q", in[0], got, want)
		}
	}
}

// TC-25-002: keys are generated and validated; traversal is impossible.
func TestKeysAreTraversalProof(t *testing.T) {
	tenant, id := uuid.New(), uuid.New()
	k := NewKey(tenant, id)
	if !ValidKey(k) || !strings.HasPrefix(k, tenant.String()+"/"+id.String()[:2]+"/"+id.String()[2:4]+"/") {
		t.Fatal(k)
	}
	l, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../x", "/etc/passwd", tenant.String() + "/../../x", tenant.String() + "/aa/bb/../../" + id.String(),
		"", "a/b/c/d", strings.ToUpper(k), k + "/", `..\..\x`} {
		if _, err := l.Put(context.Background(), bad, strings.NewReader("x"), 10); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("Put(%q): %v", bad, err)
		}
		if _, err := l.Open(context.Background(), bad); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("Open(%q): %v", bad, err)
		}
		if err := l.Delete(context.Background(), bad); !errors.Is(err, ErrInvalidKey) {
			t.Errorf("Delete(%q): %v", bad, err)
		}
	}
}

type failingReader struct{ n int }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, errors.New("connection reset")
	}
	n := len(p)
	if n > f.n {
		n = f.n
	}
	f.n -= n
	return n, nil
}

func listFiles(t *testing.T, root string) []string {
	var out []string
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// TC-25-002: local backend is atomic, hashes while streaming and enforces size.
func TestLocalStorageAtomicHashAndLimit(t *testing.T) {
	root := t.TempDir()
	l, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	k := NewKey(uuid.New(), uuid.New())
	if _, err := l.Put(ctx, k, &failingReader{n: 3000}, 1<<20); err == nil {
		t.Fatal("failing reader accepted")
	}
	if _, err := l.Put(ctx, k, bytes.NewReader(make([]byte, 101)), 100); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit: %v", err)
	}
	if files := listFiles(t, root); len(files) != 0 {
		t.Fatalf("partial files left: %v", files)
	}
	data := bytes.Repeat([]byte("trackcore"), 1000)
	res, err := l.Put(ctx, k, bytes.NewReader(data), int64(len(data)))
	sum := sha256.Sum256(data)
	if err != nil || res.Size != int64(len(data)) || res.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("put: %+v %v", res, err)
	}
	if fi, err := os.Stat(filepath.Join(root, filepath.FromSlash(k))); err != nil || fi.Size() != int64(len(data)) {
		t.Fatalf("stored file: %v", err)
	}
	obj, err := l.Open(ctx, k)
	if err != nil || obj.Size() != int64(len(data)) {
		t.Fatalf("open: %v", err)
	}
	_, _ = obj.Seek(9, io.SeekStart)
	b := make([]byte, 9)
	_, _ = io.ReadFull(obj, b)
	obj.Close()
	if string(b) != "trackcore" {
		t.Fatalf("seek read %q", b)
	}
	if err := l.Delete(ctx, k); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete(ctx, k); err != nil {
		t.Fatalf("idempotent delete: %v", err)
	}
	if _, err := l.Open(ctx, k); !errors.Is(err, ErrNotExist) {
		t.Fatalf("open deleted: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := l.Put(cctx, NewKey(uuid.New(), uuid.New()), bytes.NewReader(data), 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled put: %v", err)
	}
}

// fakeS3 is a minimal path-style S3 endpoint (PUT/GET/HEAD/DELETE).
type fakeS3 struct {
	mu   sync.Mutex
	objs map[string][]byte
	puts int
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method {
	case http.MethodPut:
		var body []byte
		if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING-") || strings.Contains(r.Header.Get("Content-Encoding"), "aws-chunked") {
			body = decodeAWSChunked(r.Body)
		} else {
			body, _ = io.ReadAll(r.Body)
		}
		f.objs[key] = body
		f.puts++
		w.Header().Set("ETag", `"`+strconv.Itoa(len(body))+`"`)
		w.WriteHeader(200)
	case http.MethodGet, http.MethodHead:
		b, ok := f.objs[key]
		if !ok {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(404)
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>missing</Message><Key>`+key+`</Key></Error>`)
			}
			return
		}
		w.Header().Set("ETag", `"`+strconv.Itoa(len(b))+`"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", time.Unix(1700000000, 0), bytes.NewReader(b))
	case http.MethodDelete:
		delete(f.objs, key)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func decodeAWSChunked(r io.Reader) []byte {
	br := bufio.NewReader(r)
	var out []byte
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return out
		}
		sizeHex, _, _ := strings.Cut(strings.TrimSpace(line), ";")
		n, err := strconv.ParseInt(sizeHex, 16, 64)
		if err != nil || n == 0 {
			return out
		}
		chunk := make([]byte, n)
		if _, err := io.ReadFull(br, chunk); err != nil {
			return out
		}
		out = append(out, chunk...)
		_, _ = br.ReadString('\n')
	}
}

// TC-25-002: S3 backend round trip against a fake endpoint, error mapping.
func TestS3Backend(t *testing.T) {
	if _, err := NewS3(S3Options{Endpoint: "", Bucket: "b", AccessKey: "a", SecretKey: "s"}); err == nil {
		t.Fatal("empty endpoint accepted")
	}
	if _, err := NewS3(S3Options{Endpoint: "http://h:9000/path", Bucket: "b", AccessKey: "a", SecretKey: "s"}); err == nil {
		t.Fatal("endpoint with path accepted")
	}
	if _, err := NewS3(S3Options{Endpoint: "h:9000", Bucket: "b"}); err == nil {
		t.Fatal("missing credentials accepted")
	}
	fake := &fakeS3{objs: map[string][]byte{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, err := NewS3(S3Options{Endpoint: srv.URL, Bucket: "media", Region: "us-east-1", AccessKey: "ak", SecretKey: "sk",
		PathStyle: true, TempDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	k := NewKey(uuid.New(), uuid.New())
	if _, err := s.Put(ctx, "../evil", strings.NewReader("x"), 10); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("invalid key: %v", err)
	}
	if _, err := s.Put(ctx, k, bytes.NewReader(make([]byte, 11)), 10); !errors.Is(err, ErrTooLarge) || fake.puts != 0 {
		t.Fatalf("too large must not upload: %v puts=%d", err, fake.puts)
	}
	data := bytes.Repeat([]byte("abc"), 500)
	res, err := s.Put(ctx, k, bytes.NewReader(data), 1<<20)
	if err != nil || res.Size != int64(len(data)) {
		t.Fatalf("put: %+v %v", res, err)
	}
	if !bytes.Equal(fake.objs["media/"+k], data) {
		t.Fatalf("stored %d bytes", len(fake.objs["media/"+k]))
	}
	obj, err := s.Open(ctx, k)
	if err != nil || obj.Size() != int64(len(data)) {
		t.Fatalf("open: %v", err)
	}
	if _, err := obj.Seek(3, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 3)
	if _, err := io.ReadFull(obj, b); err != nil || string(b) != "abc" {
		t.Fatalf("ranged read %q %v", b, err)
	}
	obj.Close()
	if err := s.Delete(ctx, k); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open(ctx, k); !errors.Is(err, ErrNotExist) {
		t.Fatalf("open missing: %v", err)
	}
	if err := s.Delete(ctx, k); err != nil {
		t.Fatalf("delete missing: %v", err)
	}
}
