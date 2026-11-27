package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// Deps are the constructor dependencies.
type Deps struct {
	DB           *database.DB
	DeviceAccess auth.DeviceAccess
	// Devices is optional; used to reject ingestion for unknown devices
	// before touching storage.
	Devices contracts.DeviceDirectory
	// Outbox is optional; media.created is enqueued in the metadata tx.
	Outbox *outbox.Outbox
	// Events is optional; device-ingested media emits the upstream "media"
	// event (Event.TYPE_MEDIA, MediaEventHandler) in the metadata tx.
	Events contracts.EventEmitter
	Config config.MediaConfig
	// Storage overrides the backend built from Config (tests, custom backends).
	Storage Storage
	Log     *slog.Logger
	Now     func() time.Time
}

// Service implements media ingestion, the upload/download API, quotas,
// retention and contracts.MediaStore.
type Service struct {
	d     Deps
	repo  repo
	store Storage
}

var _ contracts.MediaStore = (*Service)(nil)

// NewService builds the service and its storage backend.
func NewService(d Deps) (*Service, error) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	d.Log = d.Log.With("module", "media")
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Config.MaxFileBytes <= 0 {
		d.Config.MaxFileBytes = 20 << 20
	}
	st := d.Storage
	if st == nil {
		var err error
		switch d.Config.Storage {
		case "s3":
			st, err = NewS3(S3OptionsFromConfig(d.Config))
		case "", "local":
			st, err = NewLocal(d.Config.Path)
		default:
			err = fmt.Errorf("media: unknown storage %q", d.Config.Storage)
		}
		if err != nil {
			return nil, err
		}
	}
	return &Service{d: d, store: st}, nil
}

// Storage returns the active backend.
func (s *Service) Storage() Storage { return s.store }

// ------------------------------------------------------------ ingestion

type stored struct {
	id  uuid.UUID
	key string
	ct  string
	res PutResult
}

// put sniffs the content, validates it against the whitelist and declared
// type, and streams it into storage under a new key.
func (s *Service) put(ctx context.Context, tenant uuid.UUID, declared string, r io.Reader) (stored, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return stored{}, err
	}
	head = head[:n]
	if n == 0 {
		return stored{}, httpx.Invalid("file", "empty file")
	}
	ct := Sniff(head)
	if ct == "" {
		return stored{}, unsupported("content type not allowed")
	}
	if !Compatible(declared, ct) {
		return stored{}, unsupported(fmt.Sprintf("declared type %q does not match content (%s)", declared, ct))
	}
	id := uuid.New()
	key := NewKey(tenant, id)
	res, err := s.store.Put(ctx, key, io.MultiReader(bytes.NewReader(head), r), s.d.Config.MaxFileBytes)
	if errors.Is(err, ErrTooLarge) {
		return stored{}, httpx.ErrTooLarge.WithDetails([]httpx.FieldError{{Field: "file",
			Message: fmt.Sprintf("larger than %d bytes", s.d.Config.MaxFileBytes)}})
	}
	if err != nil {
		return stored{}, fmt.Errorf("media: store: %w", err)
	}
	return stored{id: id, key: key, ct: ct, res: res}, nil
}

func unsupported(msg string) error {
	return &httpx.Error{Status: http.StatusUnsupportedMediaType, Code: "unsupported_media_type", Message: msg}
}

// commit inserts metadata under the tenant quota; on failure the blob is removed.
func (s *Service) commit(ctx context.Context, scope database.Scope, m *Media, ae audit.Entry) (*Media, error) {
	var created *Media
	err := s.d.DB.Tx(ctx, scope, func(tx pgx.Tx) error {
		if err := s.repo.lockTenant(ctx, tx, m.TenantID); err != nil {
			return err
		}
		if q := s.d.Config.TenantQuotaBytes; q > 0 {
			used, _, err := s.repo.usage(ctx, tx, m.TenantID)
			if err != nil {
				return err
			}
			if used+m.Size > q {
				return httpx.ErrQuotaExceeded.WithDetails(map[string]any{"usedBytes": used, "quotaBytes": q, "fileBytes": m.Size})
			}
		}
		var err error
		if created, err = s.repo.insert(ctx, tx, m); err != nil {
			if database.IsForeignKeyViolation(err) {
				return httpx.Invalid("deviceId", "device not found")
			}
			return err
		}
		if s.d.Outbox != nil {
			env, err := eventbus.NewKeyed("media:"+created.ID.String(), contracts.TopicMediaCreated, 1, created.TenantID,
				created.CreatedAt, created.Info())
			if err != nil {
				return err
			}
			if _, err := s.d.Outbox.Enqueue(ctx, tx, env, created.DeviceID.String()); err != nil {
				return err
			}
		}
		if created.Source == SourceDevice && s.d.Events != nil {
			if _, err := s.d.Events.Emit(ctx, tx, MediaEvent(created)); err != nil {
				return err
			}
		}
		ae.TenantID = m.TenantID
		ae.ObjectType, ae.ObjectID = "media", created.ID.String()
		ae.Details = map[string]any{"deviceId": created.DeviceID, "size": created.Size, "contentType": created.ContentType,
			"sha256": created.SHA256, "source": created.Source}
		return audit.Record(ctx, tx, ae)
	})
	if err != nil {
		if derr := s.store.Delete(context.WithoutCancel(ctx), m.StorageKey); derr != nil {
			s.d.Log.Error("media: orphan blob after failed commit", "key", m.StorageKey, "err", derr)
		}
		if errors.Is(err, httpx.ErrQuotaExceeded) {
			s.d.Log.Warn("media quota exceeded", "tenant", m.TenantID, "size", m.Size)
		}
		return nil, err
	}
	if s.d.Outbox != nil {
		s.d.Outbox.Notify()
	}
	return created, nil
}

// Ingest implements contracts.MediaStore for protocol decoders (gateway /
// positions pipeline). It runs in the device's tenant scope with a device
// actor; authorization is the device identity itself.
func (s *Service) Ingest(ctx context.Context, ref contracts.DeviceRef, contentType, name string, r io.Reader,
	positionID *int64, at time.Time) (contracts.MediaInfo, error) {
	if ref.TenantID == uuid.Nil || ref.DeviceID == uuid.Nil {
		return contracts.MediaInfo{}, contracts.ErrUnknownDevice
	}
	if ref.Disabled || ref.Expired {
		return contracts.MediaInfo{}, contracts.ErrDeviceDisabled
	}
	if s.d.Devices != nil {
		if _, err := s.d.Devices.Get(ctx, ref.TenantID, ref.DeviceID); err != nil {
			return contracts.MediaInfo{}, contracts.ErrUnknownDevice
		}
	}
	st, err := s.put(ctx, ref.TenantID, contentType, r)
	if err != nil {
		return contracts.MediaInfo{}, err
	}
	if at.IsZero() {
		at = s.d.Now()
	}
	m := &Media{ID: st.id, TenantID: ref.TenantID, DeviceID: ref.DeviceID, ContentType: st.ct, Name: SafeName(name, st.ct),
		Size: st.res.Size, SHA256: st.res.SHA256, Storage: s.store.Name(), StorageKey: st.key, Source: SourceDevice,
		PositionID: positionID, CapturedAt: at.UTC()}
	ae := audit.Entry{ActorType: "device", ActorID: ref.DeviceID, Action: "media.ingest", Outcome: audit.Success}
	created, err := s.commit(ctx, database.Tenant(ref.TenantID), m, ae)
	if err != nil {
		return contracts.MediaInfo{}, err
	}
	return created.Info(), nil
}

// Upload stores a user-supplied file for a visible device. Requires a
// write-capable account and device visibility (read access suffices to
// attach media, mirroring upstream POST /devices/{id}/image).
func (s *Service) Upload(ctx context.Context, deviceID uuid.UUID, declared, name string, r io.Reader) (*Media, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.DeviceAccess.CanReadDevice(ctx, p, deviceID); err != nil {
		return nil, err
	}
	st, err := s.put(ctx, p.TenantID, declared, r)
	if err != nil {
		return nil, err
	}
	uid := p.UserID
	m := &Media{ID: st.id, TenantID: p.TenantID, DeviceID: deviceID, ContentType: st.ct, Name: SafeName(name, st.ct),
		Size: st.res.Size, SHA256: st.res.SHA256, Storage: s.store.Name(), StorageKey: st.key, Source: SourceUpload,
		UploadedBy: &uid, CapturedAt: s.d.Now()}
	return s.commit(ctx, p.Scope(), m, audit.FromContext(ctx, "media.upload", "media", st.id.String()))
}

// ------------------------------------------------------------ read API

// Get returns metadata of a media item on a visible device (404 otherwise).
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Media, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var m *Media
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		m, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("media")
	}
	if err != nil {
		return nil, err
	}
	if err := s.d.DeviceAccess.CanReadDevice(ctx, p, m.DeviceID); err != nil {
		if auth.IsDenied(err) {
			return nil, httpx.NotFound("media")
		}
		return nil, err
	}
	return m, nil
}

// List returns media of visible devices, newest first.
func (s *Service) List(ctx context.Context, f ListFilter) ([]*Media, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	var devices []uuid.UUID
	if f.DeviceID != nil {
		if err := s.d.DeviceAccess.CanReadDevice(ctx, p, *f.DeviceID); err != nil {
			return nil, err
		}
		devices = []uuid.UUID{*f.DeviceID}
	} else {
		ids, all, err := s.d.DeviceAccess.VisibleDevices(ctx, p)
		if err != nil {
			return nil, err
		}
		if !all {
			devices = append([]uuid.UUID{}, ids...)
		}
	}
	var out []*Media
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, devices, f)
		return err
	})
	return out, err
}

// Open authorizes and opens the content for streaming; the download is
// audited when audit is true (callers skip auditing ranged continuation
// requests to keep video seeking from flooding the log).
func (s *Service) Open(ctx context.Context, id uuid.UUID, auditIt bool) (*Media, Object, error) {
	m, err := s.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	obj, err := s.store.Open(ctx, m.StorageKey)
	if errors.Is(err, ErrNotExist) {
		s.d.Log.Error("media blob missing", "media", m.ID, "storage", m.Storage)
		return nil, nil, httpx.NotFound("media content")
	}
	if err != nil {
		return nil, nil, err
	}
	if auditIt {
		p, _ := auth.FromContext(ctx)
		err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
			e := audit.FromContext(ctx, "media.download", "media", m.ID.String())
			e.Details = map[string]any{"deviceId": m.DeviceID, "size": m.Size}
			return audit.Record(ctx, tx, e)
		})
		if err != nil {
			obj.Close()
			return nil, nil, err
		}
	}
	return m, obj, nil
}

// Delete removes metadata and the blob; requires device write access.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	m, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.d.DeviceAccess.CanWriteDevice(ctx, p, m.DeviceID); err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return pgx.ErrNoRows
		}
		e := audit.FromContext(ctx, "media.delete", "media", id.String())
		e.Details = map[string]any{"deviceId": m.DeviceID, "size": m.Size, "sha256": m.SHA256}
		return audit.Record(ctx, tx, e)
	})
	if database.IsNoRows(err) {
		return httpx.NotFound("media")
	}
	if err != nil {
		return err
	}
	s.removeBlob(ctx, m.TenantID, m.StorageKey)
	return nil
}

// removeBlob deletes a journaled blob and clears the journal entry; on
// failure the retention job retries.
func (s *Service) removeBlob(ctx context.Context, tenant uuid.UUID, key string) {
	ctx = context.WithoutCancel(ctx)
	if err := s.store.Delete(ctx, key); err != nil {
		s.d.Log.Warn("media blob delete failed; will retry", "err", err)
		return
	}
	if err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		return s.repo.forgetOrphan(ctx, tx, key)
	}); err != nil {
		s.d.Log.Warn("media orphan journal cleanup failed", "err", err)
	}
}

// Limits returns the upload constraints (any authenticated user).
func (s *Service) Limits(ctx context.Context) (Limits, error) {
	if _, err := auth.Require(ctx); err != nil {
		return Limits{}, err
	}
	l := Limits{MaxFileBytes: s.d.Config.MaxFileBytes, RetentionDays: s.d.Config.RetentionDays,
		QuotaLimited: s.d.Config.TenantQuotaBytes > 0}
	for ct := range AllowedTypes {
		l.ContentTypes = append(l.ContentTypes, ct)
	}
	sort.Strings(l.ContentTypes)
	l.Extensions = AcceptedExtensions()
	return l, nil
}

// Usage returns tenant usage against the quota (tenant admin only).
func (s *Service) Usage(ctx context.Context) (Usage, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return Usage{}, err
	}
	u := Usage{QuotaBytes: s.d.Config.TenantQuotaBytes, MaxFileBytes: s.d.Config.MaxFileBytes, RetentionDays: s.d.Config.RetentionDays}
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		u.Bytes, u.Files, err = s.repo.usage(ctx, tx, p.TenantID)
		return err
	})
	return u, err
}

// ------------------------------------------------------------ retention

// RetentionResult summarises one retention run.
type RetentionResult struct {
	Expired      int64 `json:"expired"`
	BlobsDeleted int64 `json:"blobsDeleted"`
	BlobErrors   int64 `json:"blobErrors"`
}

// RunRetention deletes media older than RetentionDays (0 = keep) in
// batches, audits per tenant, then deletes every journaled blob (expired,
// explicitly deleted, or cascaded from device/tenant deletion).
func (s *Service) RunRetention(ctx context.Context) (RetentionResult, error) {
	var res RetentionResult
	const batch = 500
	if days := s.d.Config.RetentionDays; days > 0 {
		cutoff := s.d.Now().Add(-time.Duration(days) * 24 * time.Hour)
		for {
			var perTenant map[uuid.UUID]int64
			err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
				var err error
				if perTenant, err = s.repo.deleteExpired(ctx, tx, cutoff, batch); err != nil {
					return err
				}
				for t, n := range perTenant {
					if err := audit.Record(ctx, tx, audit.Entry{TenantID: t, ActorType: "system", Action: "media.retention",
						ObjectType: "media", Outcome: audit.Success,
						Details: map[string]any{"deleted": n, "cutoff": cutoff, "retentionDays": days}}); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return res, err
			}
			var n int64
			for _, c := range perTenant {
				n += c
			}
			res.Expired += n
			if n < batch {
				break
			}
		}
	}
	for {
		var os []orphan
		err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			var err error
			os, err = s.repo.orphans(ctx, tx, batch)
			return err
		})
		if err != nil {
			return res, err
		}
		for _, o := range os {
			if o.Storage != s.store.Name() {
				res.BlobErrors++ // written by a different backend; left for manual cleanup
				continue
			}
			if err := s.store.Delete(ctx, o.Key); err != nil && !errors.Is(err, ErrInvalidKey) {
				res.BlobErrors++
				continue
			}
			if err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error { return s.repo.forgetOrphan(ctx, tx, o.Key) }); err != nil {
				return res, err
			}
			res.BlobsDeleted++
		}
		if len(os) < batch || res.BlobErrors > 0 {
			break
		}
	}
	if res.Expired > 0 || res.BlobsDeleted > 0 || res.BlobErrors > 0 {
		s.d.Log.Info("media retention", "expired", res.Expired, "blobsDeleted", res.BlobsDeleted, "blobErrors", res.BlobErrors)
	}
	return res, nil
}
