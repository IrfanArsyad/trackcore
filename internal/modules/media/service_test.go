package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/testutil/pgtest"
)

// fakeDeviceAccess: tenant admins see every device of their tenant (as
// recorded in tenantOf); other users see linked devices only.
type fakeDeviceAccess struct {
	mu       sync.Mutex
	tenantOf map[uuid.UUID]uuid.UUID
	links    map[uuid.UUID][]uuid.UUID
}

func (f *fakeDeviceAccess) VisibleDevices(_ context.Context, p *auth.Principal) ([]uuid.UUID, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if p.IsAdmin() {
		return nil, true, nil
	}
	return append([]uuid.UUID{}, f.links[p.UserID]...), false, nil
}
func (f *fakeDeviceAccess) CanReadDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	f.mu.Lock()
	t, ok := f.tenantOf[id]
	f.mu.Unlock()
	if !ok || t != p.TenantID {
		return httpx.NotFound("device")
	}
	ids, all, _ := f.VisibleDevices(ctx, p)
	if all {
		return nil
	}
	for _, x := range ids {
		if x == id {
			return nil
		}
	}
	return httpx.NotFound("device")
}
func (f *fakeDeviceAccess) CanWriteDevice(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if err := f.CanReadDevice(ctx, p, id); err != nil {
		return err
	}
	if !p.CanWriteDevices() {
		return httpx.Forbidden("device modification not permitted")
	}
	return nil
}

type tenv struct {
	db         *pgtest.DB
	s          *Service
	acc        *fakeDeviceAccess
	root       string
	ta, tb     uuid.UUID
	devA, devB uuid.UUID
	devA2      uuid.UUID
}

func setup(t *testing.T, cfg config.MediaConfig, mut ...func(*Deps)) *tenv {
	t.Helper()
	db := pgtest.New(t)
	e := &tenv{db: db, ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B"), root: t.TempDir()}
	e.devA = insertDevice(t, db, e.ta, "media-a-1")
	e.devA2 = insertDevice(t, db, e.ta, "media-a-2")
	e.devB = insertDevice(t, db, e.tb, "media-b-1")
	e.acc = &fakeDeviceAccess{tenantOf: map[uuid.UUID]uuid.UUID{e.devA: e.ta, e.devA2: e.ta, e.devB: e.tb}, links: map[uuid.UUID][]uuid.UUID{}}
	cfg.Storage, cfg.Path = "local", e.root
	d := Deps{DB: db.DB, DeviceAccess: e.acc, Config: cfg}
	for _, m := range mut {
		m(&d)
	}
	s, err := NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	e.s = s
	return e
}

func insertDevice(t *testing.T, db *pgtest.DB, tenant uuid.UUID, uid string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := db.Tx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,$2,$2) RETURNING id`, tenant, uid).Scan(&id)
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func admin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func ref(tenant, dev uuid.UUID) contracts.DeviceRef {
	return contracts.DeviceRef{TenantID: tenant, DeviceID: dev, UniqueID: "x"}
}

func (e *tenv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.ReadTx(context.Background(), database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func blobCount(t *testing.T, root string) int {
	n := 0
	_ = filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// TC-25-001: device ingestion with metadata, sha256, outbox event and audit.
func TestIngestFromDevice(t *testing.T) {
	var ob *outbox.Outbox
	e := setup(t, config.MediaConfig{MaxFileBytes: 1 << 20}, func(d *Deps) {
		ob = outbox.New(d.DB, outbox.Options{}, nil)
		if err := ob.Register(outbox.Consumer{Name: "test.media", Topics: []string{contracts.TopicMediaCreated},
			Handler: func(context.Context, eventbus.Envelope) error { return nil }}); err != nil {
			t.Fatal(err)
		}
		d.Outbox = ob
	})
	pid := int64(55)
	at := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	info, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "jpg", "../cam1.jpg", bytes.NewReader(jpegBytes), &pid, at)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(jpegBytes)
	if info.ContentType != "image/jpeg" || info.Size != int64(len(jpegBytes)) || info.SHA256 != hex.EncodeToString(sum[:]) ||
		info.Name != "cam1.jpg" || *info.PositionID != pid || !info.CreatedAt.Equal(at) || info.TenantID != e.ta {
		t.Fatalf("info: %+v", info)
	}
	if n := e.count(t, `SELECT count(*) FROM outbox WHERE topic=$1 AND consumer='test.media'`, contracts.TopicMediaCreated); n != 1 {
		t.Fatalf("outbox rows: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action='media.ingest' AND actor_type='device' AND actor_id=$1 AND tenant_id=$2`, e.devA, e.ta); n != 1 {
		t.Fatalf("ingest audit: %d", n)
	}
	// invalid inputs: unknown/disabled device, bad content, mismatch
	if _, err := e.s.Ingest(context.Background(), contracts.DeviceRef{}, "", "", bytes.NewReader(jpegBytes), nil, at); !errors.Is(err, contracts.ErrUnknownDevice) {
		t.Fatalf("no device: %v", err)
	}
	dis := ref(e.ta, e.devA)
	dis.Disabled = true
	if _, err := e.s.Ingest(context.Background(), dis, "", "", bytes.NewReader(jpegBytes), nil, at); !errors.Is(err, contracts.ErrDeviceDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "x.html", strings.NewReader("<html><script>alert(1)</script>"), nil, at); httpx.AsError(err).Status != http.StatusUnsupportedMediaType {
		t.Fatalf("html: %v", err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "image/png", "", bytes.NewReader(jpegBytes), nil, at); httpx.AsError(err).Status != http.StatusUnsupportedMediaType {
		t.Fatalf("mismatch: %v", err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(nil), nil, at); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("empty: %v", err)
	}
	// a device id from another tenant violates the tenant-aware FK
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devB), "", "", bytes.NewReader(pngBytes), nil, at); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("foreign device: %v", err)
	}
	if n := blobCount(t, e.root); n != 1 {
		t.Fatalf("rejected ingests left blobs: %d", n)
	}
}

// TC-25-005: size limit and tenant quota; no blobs left behind.
func TestSizeLimitAndQuota(t *testing.T) {
	e := setup(t, config.MediaConfig{MaxFileBytes: 3000, TenantQuotaBytes: 5000})
	big := append(append([]byte{}, jpegBytes...), make([]byte, 2000)...)
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(big), nil, time.Time{}); !errors.Is(err, httpx.ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(jpegBytes), nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(jpegBytes), nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// 2 x 2011 bytes used; a third exceeds 5000
	_, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(jpegBytes), nil, time.Time{})
	if !errors.Is(err, httpx.ErrQuotaExceeded) {
		t.Fatalf("quota: %v", err)
	}
	// quota is per tenant: tenant B is unaffected
	if _, err := e.s.Ingest(context.Background(), ref(e.tb, e.devB), "", "", bytes.NewReader(jpegBytes), nil, time.Time{}); err != nil {
		t.Fatalf("tenant B: %v", err)
	}
	if n := blobCount(t, e.root); n != 3 {
		t.Fatalf("blobs: %d", n)
	}
	u, err := e.s.Usage(admin(e.ta))
	if err != nil || u.Files != 2 || u.Bytes != int64(2*len(jpegBytes)) || u.QuotaBytes != 5000 {
		t.Fatalf("usage: %+v %v", u, err)
	}
	if _, err := e.s.Usage(auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: e.ta, Role: auth.RoleOperator})); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("usage as operator: %v", err)
	}
}

// concurrent ingests cannot overshoot the quota (advisory lock).
func TestQuotaConcurrency(t *testing.T) {
	e := setup(t, config.MediaConfig{MaxFileBytes: 1 << 20, TenantQuotaBytes: int64(3 * len(pngBytes))})
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(pngBytes), nil, time.Time{}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 3 || e.count(t, `SELECT count(*) FROM media WHERE tenant_id=$1`, e.ta) != 3 || blobCount(t, e.root) != 3 {
		t.Fatalf("accepted %d", ok)
	}
}

func newRouter(e *tenv) http.Handler {
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			var p *auth.Principal
			switch req.Header.Get("X-Test-As") {
			case "admin":
				p = pgtest.Admin(e.ta)
			case "otherTenant":
				p = pgtest.Admin(e.tb)
			case "operator": // linked to devA2 only
				p = &auth.Principal{UserID: operatorID, TenantID: e.ta, Role: auth.RoleOperator}
			case "viewer":
				p = &auth.Principal{UserID: viewerID, TenantID: e.ta, Role: auth.RoleViewer}
			case "deviceReadonly": // operator with the device-read-only flag, linked to devA
				p = &auth.Principal{UserID: devroID, TenantID: e.ta, Role: auth.RoleOperator, DeviceReadonly: true}
			}
			if p != nil {
				req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			}
			next.ServeHTTP(w, req)
		})
	})
	(&Module{Service: e.s}).Routes(r)
	return r
}

var (
	operatorID = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	viewerID   = uuid.MustParse("00000000-0000-0000-0000-0000000000a2")
	devroID    = uuid.MustParse("00000000-0000-0000-0000-0000000000a3")
)

func multipartBody(t *testing.T, deviceID string, filename, ct string, data []byte) (*bytes.Buffer, string) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if deviceID != "" {
		_ = mw.WriteField("deviceId", deviceID)
	}
	if data != nil {
		h := make(map[string][]string)
		h["Content-Disposition"] = []string{`form-data; name="file"; filename="` + filename + `"`}
		if ct != "" {
			h["Content-Type"] = []string{ct}
		}
		pw, _ := mw.CreatePart(h)
		_, _ = pw.Write(data)
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

// TC-25-001/003/005: upload API, authorized Range streaming, audit and the
// unauthenticated / other-user / cross-tenant denial matrix.
func TestUploadStreamAndAuthorization(t *testing.T) {
	e := setup(t, config.MediaConfig{MaxFileBytes: 1 << 20})
	e.acc.links[operatorID] = []uuid.UUID{e.devA2}
	e.acc.links[viewerID] = []uuid.UUID{e.devA}
	e.acc.links[devroID] = []uuid.UUID{e.devA}
	h := newRouter(e)
	do := func(as, method, path string, body io.Reader, ct string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, body)
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		req.Header.Set("X-Test-As", as)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	body, ct := multipartBody(t, e.devA.String(), "front.mp4", "video/mp4", mp4Bytes)
	w := do("admin", http.MethodPost, "/media", body, ct, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var m Media
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if m.ContentType != "video/mp4" || m.Source != SourceUpload || m.Name != "front.mp4" || m.UploadedBy == nil {
		t.Fatalf("media: %+v", m)
	}
	// rejected uploads
	for name, c := range map[string]struct {
		as     string
		dev    string
		file   []byte
		ct     string
		status int
	}{
		"html":          {"admin", e.devA.String(), []byte("<html><body>x</body></html>"), "text/html", 415},
		"svg":           {"admin", e.devA.String(), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), "image/svg+xml", 415},
		"no device":     {"admin", "", pngBytes, "image/png", 422},
		"bad device":    {"admin", "nope", pngBytes, "image/png", 422},
		"no file":       {"admin", e.devA.String(), nil, "", 422},
		"cross-tenant":  {"otherTenant", e.devA.String(), pngBytes, "image/png", 404},
		"unlinked user": {"operator", e.devA.String(), pngBytes, "image/png", 404},
		"viewer":        {"viewer", e.devA.String(), pngBytes, "image/png", 403},
		"anonymous":     {"", e.devA.String(), pngBytes, "image/png", 401},
	} {
		b, ctype := multipartBody(t, c.dev, "f", c.ct, c.file)
		if w := do(c.as, http.MethodPost, "/media", b, ctype, nil); w.Code != c.status {
			t.Errorf("%s: %d want %d (%s)", name, w.Code, c.status, w.Body)
		}
	}
	// device-read-only users may still upload (device data, not a device
	// definition edit); a ".jpeg" name is accepted and kept as a JPEG
	if b, ctype := multipartBody(t, e.devA.String(), "photo.jpeg", "image/jpeg", jpegBytes); true {
		w := do("deviceReadonly", http.MethodPost, "/media", b, ctype, nil)
		var up Media
		_ = json.Unmarshal(w.Body.Bytes(), &up)
		if w.Code != http.StatusCreated || up.ContentType != "image/jpeg" {
			t.Fatalf("device-readonly jpeg upload: %d %s", w.Code, w.Body)
		}
		if w := do("deviceReadonly", http.MethodDelete, "/media/"+up.ID.String(), nil, "", nil); w.Code != http.StatusForbidden {
			t.Fatalf("device-readonly delete: %d", w.Code)
		}
		if w := do("admin", http.MethodDelete, "/media/"+up.ID.String(), nil, "", nil); w.Code != http.StatusNoContent {
			t.Fatalf("admin delete: %d", w.Code)
		}
	}
	if w := do("admin", http.MethodPost, "/media", strings.NewReader("{}"), "application/json", nil); w.Code != 415 {
		t.Errorf("non-multipart: %d", w.Code)
	}
	// full download, then ranged request (206)
	w = do("admin", http.MethodGet, "/media/"+m.ID.String()+"/content", nil, "", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), mp4Bytes) || w.Header().Get("Content-Type") != "video/mp4" ||
		!strings.HasPrefix(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(w.Header().Get("Content-Disposition"), `filename=front.mp4`) || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("download: %d %v", w.Code, w.Header())
	}
	w = do("admin", http.MethodGet, "/media/"+m.ID.String()+"/content", nil, "", map[string]string{"Range": "bytes=4-11"})
	if w.Code != http.StatusPartialContent || string(w.Body.Bytes()) != "ftypmp42" ||
		w.Header().Get("Content-Range") != "bytes 4-11/"+strconv.Itoa(len(mp4Bytes)) {
		t.Fatalf("range: %d %q %s", w.Code, w.Body, w.Header().Get("Content-Range"))
	}
	w = do("admin", http.MethodGet, "/media/"+m.ID.String()+"/content", nil, "", map[string]string{"If-None-Match": `"` + m.SHA256 + `"`})
	if w.Code != http.StatusNotModified {
		t.Fatalf("conditional: %d", w.Code)
	}
	w = do("admin", http.MethodGet, "/media/"+m.ID.String()+"/content?download=1", nil, "", nil)
	if !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("attachment: %s", w.Header().Get("Content-Disposition"))
	}
	// viewer linked to devA can read but not delete; others get 404
	if w := do("viewer", http.MethodGet, "/media/"+m.ID.String(), nil, "", nil); w.Code != 200 {
		t.Fatalf("viewer get: %d", w.Code)
	}
	for _, c := range []struct {
		as, method, path string
		code             int
	}{
		{"", http.MethodGet, "/media/" + m.ID.String(), 401},
		{"", http.MethodGet, "/media/" + m.ID.String() + "/content", 401},
		{"", http.MethodDelete, "/media/" + m.ID.String(), 401},
		{"operator", http.MethodGet, "/media/" + m.ID.String(), 404},
		{"operator", http.MethodGet, "/media/" + m.ID.String() + "/content", 404},
		{"operator", http.MethodDelete, "/media/" + m.ID.String(), 404},
		{"otherTenant", http.MethodGet, "/media/" + m.ID.String(), 404},
		{"otherTenant", http.MethodGet, "/media/" + m.ID.String() + "/content", 404},
		{"otherTenant", http.MethodDelete, "/media/" + m.ID.String(), 404},
		{"viewer", http.MethodDelete, "/media/" + m.ID.String(), 403},
		// device-read-only: may view (and upload, below) but not delete device
		// evidence — same rule as position deletion (CanWriteDevice); the UI
		// hides Delete via the writeDevices capability.
		{"deviceReadonly", http.MethodGet, "/media/" + m.ID.String(), 200},
		{"deviceReadonly", http.MethodDelete, "/media/" + m.ID.String(), 403},
		{"admin", http.MethodGet, "/media/not-a-uuid", 404},
		{"admin", http.MethodGet, "/media/" + uuid.NewString() + "/content", 404},
		{"operator", http.MethodGet, "/media?deviceId=" + e.devA.String(), 404},
		{"admin", http.MethodGet, "/media?from=2025-01-02T00:00:00Z&to=2025-01-01T00:00:00Z", 422},
	} {
		if w := do(c.as, c.method, c.path, nil, "", nil); w.Code != c.code {
			t.Errorf("%s %s %s: %d want %d", c.as, c.method, c.path, w.Code, c.code)
		}
	}
	// listings are filtered by visibility
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA2), "", "", bytes.NewReader(pngBytes), nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []Media `json:"items"`
	}
	w = do("operator", http.MethodGet, "/media", nil, "", nil)
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].DeviceID != e.devA2 {
		t.Fatalf("operator list: %s", w.Body)
	}
	w = do("otherTenant", http.MethodGet, "/media", nil, "", nil)
	list.Items = nil
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	if len(list.Items) != 0 {
		t.Fatalf("cross-tenant list: %s", w.Body)
	}
	w = do("admin", http.MethodGet, "/media?limit=1", nil, "", nil)
	var page struct {
		Items      []Media `json:"items"`
		NextCursor string  `json:"nextCursor"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("pagination: %s", w.Body)
	}
	// audit: upload + 2 downloads (full + attachment; ranged and 304 conditional
	// continuation requests are not separately audited) then delete
	if w := do("admin", http.MethodDelete, "/media/"+m.ID.String(), nil, "", nil); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := do("admin", http.MethodGet, "/media/"+m.ID.String(), nil, "", nil); w.Code != 404 {
		t.Fatalf("after delete: %d", w.Code)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE object_id=$1 AND action='media.upload'`, m.ID.String()); n != 1 {
		t.Fatalf("upload audit: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE object_id=$1 AND action='media.download'`, m.ID.String()); n < 2 {
		t.Fatalf("download audit: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE object_id=$1 AND action='media.delete'`, m.ID.String()); n != 1 {
		t.Fatalf("delete audit: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM media_orphans`); n != 0 {
		t.Fatalf("journal not cleared: %d", n)
	}
	if n := blobCount(t, e.root); n != 1 { // devA2 png remains
		t.Fatalf("blobs after delete: %d", n)
	}
	// usage endpoint
	if w := do("admin", http.MethodGet, "/media/usage", nil, "", nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"files":1`) {
		t.Fatalf("usage: %d %s", w.Code, w.Body)
	}
}

// TC-25-005: retention deletes expired metadata and blobs, journals cascade
// deletions (device removal) and audits per tenant.
func TestRetentionAndCascadeJournal(t *testing.T) {
	e := setup(t, config.MediaConfig{MaxFileBytes: 1 << 20, RetentionDays: 30})
	old, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(pngBytes), nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(jpegBytes), nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.Ingest(context.Background(), ref(e.tb, e.devB), "", "", bytes.NewReader(pngBytes), nil, time.Time{}); err != nil {
		t.Fatal(err)
	}
	e.db.Exec(t, `UPDATE media SET created_at = now() - interval '31 days' WHERE id=$1`, old.ID)
	// deleting device B cascades its media; the trigger journals the blob
	e.db.Exec(t, `DELETE FROM devices WHERE id=$1`, e.devB)
	if n := e.count(t, `SELECT count(*) FROM media_orphans`); n != 1 {
		t.Fatalf("cascade journal: %d", n)
	}
	res, err := e.s.RunRetention(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Expired != 1 || res.BlobsDeleted != 2 || res.BlobErrors != 0 {
		t.Fatalf("retention: %+v", res)
	}
	if n := blobCount(t, e.root); n != 1 {
		t.Fatalf("blobs left: %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE action='media.retention' AND tenant_id=$1 AND actor_type='system'`, e.ta); n != 1 {
		t.Fatalf("retention audit: %d", n)
	}
	if _, err := e.s.Get(admin(e.ta), old.ID); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("expired still visible: %v", err)
	}
	// RetentionDays 0 keeps media forever but still sweeps the journal
	e.s.d.Config.RetentionDays = 0
	e.db.Exec(t, `UPDATE media SET created_at = now() - interval '3650 days'`)
	res, err = e.s.RunRetention(context.Background())
	if err != nil || res.Expired != 0 {
		t.Fatalf("keep forever: %+v %v", res, err)
	}
	if jobs := (&Module{Service: e.s}).Jobs(); len(jobs) != 1 || jobs[0].Name != "media.retention" {
		t.Fatal("job missing")
	}
}

// failing storage proves metadata is never written without a blob.
type brokenStorage struct{ Storage }

func (brokenStorage) Put(context.Context, string, io.Reader, int64) (PutResult, error) {
	return PutResult{}, errors.New("disk full")
}

func TestStorageFailureLeavesNoMetadata(t *testing.T) {
	e := setup(t, config.MediaConfig{MaxFileBytes: 1 << 20}, func(d *Deps) { d.Storage = brokenStorage{} })
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "", bytes.NewReader(pngBytes), nil, time.Time{}); err == nil {
		t.Fatal("storage failure ignored")
	}
	if n := e.count(t, `SELECT count(*) FROM media`); n != 0 {
		t.Fatalf("metadata without blob: %d", n)
	}
}

func TestNewServiceConfigErrors(t *testing.T) {
	if _, err := NewService(Deps{Config: config.MediaConfig{Storage: "ftp"}}); err == nil {
		t.Fatal("unknown storage accepted")
	}
	if _, err := NewService(Deps{Config: config.MediaConfig{Storage: "s3"}}); err == nil {
		t.Fatal("s3 without endpoint accepted")
	}
	if _, err := New(Deps{Config: config.MediaConfig{Storage: "local"}}); err == nil {
		t.Fatal("local without path accepted")
	}
	m, err := New(Deps{Config: config.MediaConfig{Storage: "local", Path: t.TempDir()}})
	if err != nil || m.Manifest().ID != "media" || m.Manifest().Required {
		t.Fatalf("module: %v", err)
	}
}

// fakeEmitter records events emitted inside the media transaction.
type fakeEmitter struct {
	mu   sync.Mutex
	evs  []contracts.NewEvent
	fail error
}

func (f *fakeEmitter) Emit(_ context.Context, tx pgx.Tx, ev contracts.NewEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if tx == nil {
		return false, errors.New("emit outside a transaction")
	}
	if f.fail != nil {
		return false, f.fail
	}
	f.evs = append(f.evs, ev)
	return true, nil
}

// Upstream Event.TYPE_MEDIA: media a device sends emits one "media" event
// (attributes media=image|video|audio, file) atomically with the metadata
// row; user uploads do not; a failing emit rolls the ingestion back.
func TestIngestEmitsMediaEvent(t *testing.T) {
	em := &fakeEmitter{}
	e := setup(t, config.MediaConfig{MaxFileBytes: 1 << 20}, func(d *Deps) { d.Events = em })
	pid := int64(77)
	at := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	info, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "cam.jpg", bytes.NewReader(jpegBytes), &pid, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(em.evs) != 1 {
		t.Fatalf("events: %+v", em.evs)
	}
	ev := em.evs[0]
	if ev.Type != contracts.EventMedia || ev.TenantID != e.ta || ev.DeviceID != e.devA || !ev.EventTime.Equal(at) ||
		ev.PositionID == nil || *ev.PositionID != pid || ev.Key != "media:"+e.devA.String()+":"+info.ID.String() ||
		ev.Attributes["media"] != "image" || ev.Attributes["file"] != "cam.jpg" || ev.Attributes["mediaId"] != info.ID.String() {
		t.Fatalf("media event: %+v", ev)
	}
	// user uploads are not device media events (upstream emits only for decoded positions)
	if _, err := e.s.Upload(admin(e.ta), e.devA, "", "up.png", bytes.NewReader(pngBytes)); err != nil {
		t.Fatal(err)
	}
	if len(em.evs) != 1 {
		t.Fatalf("upload emitted a media event: %+v", em.evs)
	}
	// emit failure → no metadata row, no orphan blob
	before := e.count(t, `SELECT count(*) FROM media`)
	blobs := blobCount(t, e.root)
	em.fail = errors.New("boom")
	if _, err := e.s.Ingest(context.Background(), ref(e.ta, e.devA), "", "x.png", bytes.NewReader(pngBytes), nil, at); err == nil {
		t.Fatal("ingest succeeded although the event could not be emitted")
	}
	if e.count(t, `SELECT count(*) FROM media`) != before || blobCount(t, e.root) != blobs {
		t.Fatal("failed ingestion left a row or blob behind")
	}
	// kind mapping
	for ct, want := range map[string]string{"video/mp4": "video", "audio/mpeg": "audio", "application/pdf": "file"} {
		if got := MediaEvent(&Media{ContentType: ct, CapturedAt: at}).Attributes["media"]; got != want {
			t.Fatalf("%s → %v", ct, got)
		}
	}
}
