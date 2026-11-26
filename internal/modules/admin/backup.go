package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// BackupInfo describes one encrypted backup file.
type BackupInfo struct {
	Name      string    `json:"name"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	SHA256    string    `json:"sha256,omitempty"`
}

// RestoreResult is returned after a successful restore.
type RestoreResult struct {
	Name            string    `json:"name"`
	RestoredAt      time.Time `json:"restoredAt"`
	DurationMs      int64     `json:"durationMs"`
	RestartRequired bool      `json:"restartRequired"`
}

var backupNameRe = regexp.MustCompile(`^trackcore-[0-9]{8}T[0-9]{6}Z(-[0-9]{1,3})?\.tcbk$`)

const (
	backupTimeLayout = "20060102T150405Z"
	tmpPrefix        = ".tmp-backup-"
	restorePrefix    = ".tmp-restore-"
)

// ErrBusy is returned when another backup or restore is running.
var ErrBusy = httpx.Conflict("another backup or restore is in progress")

// BackupService implements TC-26-007: encrypted pg_dump backups, listing,
// download, deletion, scheduled backups with retention and restore.
type BackupService struct {
	db         *database.DB
	dir        string
	passphrase string
	keep       int
	kdf        KDFParams
	dumper     Dumper
	log        *slog.Logger
	now        func() time.Time
	// onRestore runs after a successful restore (cache invalidation, pool reset).
	onRestore func()

	busy sync.Mutex
}

func (b *BackupService) path(name string) (string, error) {
	if !backupNameRe.MatchString(name) {
		return "", httpx.NotFound("backup")
	}
	p := filepath.Join(b.dir, name)
	if filepath.Dir(p) != filepath.Clean(b.dir) {
		return "", httpx.NotFound("backup")
	}
	return p, nil
}

// List returns backups newest first.
func (b *BackupService) List(ctx context.Context) ([]BackupInfo, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, err
	}
	return b.list()
}

func (b *BackupService) list() ([]BackupInfo, error) {
	entries, err := os.ReadDir(b.dir)
	if errors.Is(err, os.ErrNotExist) {
		return []BackupInfo{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("backup: list: %w", err)
	}
	out := []BackupInfo{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !backupNameRe.MatchString(e.Name()) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		info := BackupInfo{Name: e.Name(), Size: fi.Size(), CreatedAt: fi.ModTime().UTC()}
		if t, err := time.Parse(backupTimeLayout, e.Name()[len("trackcore-"):len("trackcore-")+len(backupTimeLayout)]); err == nil {
			info.CreatedAt = t.UTC()
		}
		if sum, err := os.ReadFile(filepath.Join(b.dir, e.Name()+".sha256")); err == nil {
			if f := strings.Fields(string(sum)); len(f) > 0 && len(f[0]) == 64 {
				info.SHA256 = f[0]
			}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].Name > out[j].Name
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// Create runs a backup for a server administrator.
func (b *BackupService) Create(ctx context.Context) (BackupInfo, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return BackupInfo{}, err
	}
	return b.create(ctx, "manual")
}

func (b *BackupService) create(ctx context.Context, trigger string) (BackupInfo, error) {
	if b.passphrase == "" {
		return BackupInfo{}, httpx.ErrPrecondition.WithDetails(map[string]string{"reason": ErrNoPassphrase.Error()}).WithCause(ErrNoPassphrase)
	}
	if b.dumper == nil {
		return BackupInfo{}, httpx.Unavailable("backup dumper not configured")
	}
	if !b.busy.TryLock() {
		return BackupInfo{}, ErrBusy
	}
	defer b.busy.Unlock()
	start := b.now()
	info, err := b.dump(ctx, start)
	details := map[string]any{"trigger": trigger, "durationMs": b.now().Sub(start).Milliseconds()}
	if err != nil {
		b.log.Error("backup failed", "trigger", trigger, "err", err)
		details["error"] = truncate(err.Error(), 500)
		_ = serverAudit(ctx, b.db, "backup.create", "backup", "", "failure", details)
		return BackupInfo{}, err
	}
	details["size"], details["sha256"] = info.Size, info.SHA256
	b.log.Info("backup created", "name", info.Name, "size", info.Size, "trigger", trigger)
	if err := serverAudit(ctx, b.db, "backup.create", "backup", info.Name, "success", details); err != nil {
		b.log.Warn("backup audit failed", "err", err)
	}
	return info, nil
}

func (b *BackupService) dump(ctx context.Context, at time.Time) (BackupInfo, error) {
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return BackupInfo{}, fmt.Errorf("backup: create directory: %w", err)
	}
	name := "trackcore-" + at.UTC().Format(backupTimeLayout) + ".tcbk"
	for i := 1; ; i++ {
		if _, err := os.Lstat(filepath.Join(b.dir, name)); errors.Is(err, os.ErrNotExist) {
			break
		}
		if i > 999 {
			return BackupInfo{}, errors.New("backup: too many backups in the same second")
		}
		name = fmt.Sprintf("trackcore-%s-%d.tcbk", at.UTC().Format(backupTimeLayout), i)
	}
	tmp, err := os.CreateTemp(b.dir, tmpPrefix+"*")
	if err != nil {
		return BackupInfo{}, fmt.Errorf("backup: temp file: %w", err)
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return BackupInfo{}, err
	}
	h := sha256.New()
	enc, err := NewEncryptWriter(io.MultiWriter(tmp, h), b.passphrase, b.kdf)
	if err != nil {
		return BackupInfo{}, err
	}
	if err := b.dumper.Dump(ctx, enc); err != nil {
		return BackupInfo{}, fmt.Errorf("backup: dump: %w", err)
	}
	if err := enc.Close(); err != nil {
		return BackupInfo{}, fmt.Errorf("backup: encrypt: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return BackupInfo{}, err
	}
	fi, err := tmp.Stat()
	if err != nil {
		return BackupInfo{}, err
	}
	if err := tmp.Close(); err != nil {
		return BackupInfo{}, err
	}
	final := filepath.Join(b.dir, name)
	if err := os.Rename(tmpName, final); err != nil {
		return BackupInfo{}, fmt.Errorf("backup: rename: %w", err)
	}
	ok = true
	sum := hex.EncodeToString(h.Sum(nil))
	_ = os.WriteFile(final+".sha256", []byte(sum+"  "+name+"\n"), 0o600)
	syncDir(b.dir)
	return BackupInfo{Name: name, Size: fi.Size(), CreatedAt: at.UTC().Truncate(time.Second), SHA256: sum}, nil
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// Open returns the encrypted backup for download (server admin only).
func (b *BackupService) Open(ctx context.Context, name string) (*os.File, BackupInfo, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return nil, BackupInfo{}, err
	}
	p, err := b.path(name)
	if err != nil {
		return nil, BackupInfo{}, err
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return nil, BackupInfo{}, httpx.NotFound("backup")
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, BackupInfo{}, httpx.NotFound("backup")
	}
	_ = serverAudit(ctx, b.db, "backup.download", "backup", name, "success", map[string]any{"size": fi.Size()})
	return f, BackupInfo{Name: name, Size: fi.Size(), CreatedAt: fi.ModTime().UTC()}, nil
}

// Delete removes a backup and its checksum file.
func (b *BackupService) Delete(ctx context.Context, name string) error {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return err
	}
	p, err := b.path(name)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return httpx.NotFound("backup")
	}
	if err := os.Remove(p); err != nil {
		return fmt.Errorf("backup: delete: %w", err)
	}
	_ = os.Remove(p + ".sha256")
	return serverAudit(ctx, b.db, "backup.delete", "backup", name, "success", nil)
}

// Prune keeps the newest keep backups (keep <= 0 keeps everything) and
// removes stale temporary files older than a day.
func (b *BackupService) Prune(ctx context.Context) (int, error) {
	if b.keep <= 0 {
		return 0, nil
	}
	list, err := b.list()
	if err != nil {
		return 0, err
	}
	removed := 0
	for i := b.keep; i < len(list); i++ {
		p := filepath.Join(b.dir, list[i].Name)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, err
		}
		_ = os.Remove(p + ".sha256")
		removed++
	}
	if entries, err := os.ReadDir(b.dir); err == nil {
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), tmpPrefix) && !strings.HasPrefix(e.Name(), restorePrefix) {
				continue
			}
			if fi, err := e.Info(); err == nil && b.now().Sub(fi.ModTime()) > 24*time.Hour {
				_ = os.Remove(filepath.Join(b.dir, e.Name()))
			}
		}
	}
	if removed > 0 {
		b.log.Info("old backups pruned", "removed", removed, "keep", b.keep)
		_ = serverAudit(ctx, b.db, "backup.prune", "backup", "", "success", map[string]any{"removed": removed, "keep": b.keep})
	}
	return removed, nil
}

// RunScheduled is the admin.backup job: create then prune.
func (b *BackupService) RunScheduled(ctx context.Context) error {
	if _, err := b.create(ctx, "scheduled"); err != nil {
		return err
	}
	_, err := b.Prune(ctx)
	return err
}

// RestorePhrase is the confirmation the caller must send for name.
func RestorePhrase(name string) string { return "RESTORE " + name }

// Restore decrypts and fully authenticates the backup into a temporary file,
// then replaces the database contents with pg_restore --clean. Every
// connection should be considered stale afterwards; a restart is required.
func (b *BackupService) Restore(ctx context.Context, name, confirm string) (RestoreResult, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return RestoreResult{}, err
	}
	p, err := b.path(name)
	if err != nil {
		return RestoreResult{}, err
	}
	if confirm != RestorePhrase(name) {
		return RestoreResult{}, httpx.Invalid("confirm", fmt.Sprintf("must be exactly %q", RestorePhrase(name)))
	}
	if b.passphrase == "" {
		return RestoreResult{}, httpx.ErrPrecondition.WithDetails(map[string]string{"reason": ErrNoPassphrase.Error()})
	}
	if b.dumper == nil {
		return RestoreResult{}, httpx.Unavailable("backup dumper not configured")
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return RestoreResult{}, httpx.NotFound("backup")
	}
	if !b.busy.TryLock() {
		return RestoreResult{}, ErrBusy
	}
	defer b.busy.Unlock()

	start := b.now()
	_ = serverAudit(ctx, b.db, "backup.restore.start", "backup", name, "success", nil)
	b.log.Warn("database restore started", "name", name)
	plain, err := b.decryptToTemp(p)
	if err != nil {
		_ = serverAudit(ctx, b.db, "backup.restore", "backup", name, "failure", map[string]any{"error": err.Error()})
		if errors.Is(err, ErrBackupAuth) || errors.Is(err, ErrBackupFormat) {
			return RestoreResult{}, httpx.Invalid("name", err.Error())
		}
		return RestoreResult{}, err
	}
	defer func() { _ = plain.Close(); _ = os.Remove(plain.Name()) }()

	rctx := context.WithoutCancel(ctx) // never abort pg_restore midway because the client went away
	restoreErr := b.dumper.Restore(rctx, plain)
	if b.onRestore != nil {
		b.onRestore()
	}
	res := RestoreResult{Name: name, RestoredAt: b.now().UTC(), DurationMs: b.now().Sub(start).Milliseconds(), RestartRequired: true}
	if restoreErr != nil {
		b.log.Error("database restore failed", "name", name, "err", restoreErr)
		_ = serverAudit(rctx, b.db, "backup.restore", "backup", name, "failure", map[string]any{"error": truncate(restoreErr.Error(), 500)})
		return RestoreResult{}, fmt.Errorf("backup: restore: %w", restoreErr)
	}
	b.log.Warn("database restore completed; restart TrackCore", "name", name, "durationMs", res.DurationMs)
	_ = serverAudit(rctx, b.db, "backup.restore", "backup", name, "success", map[string]any{"durationMs": res.DurationMs})
	return res, nil
}

// decryptToTemp writes the verified plaintext archive to a 0600 temp file and
// returns it rewound. Nothing reaches pg_restore unless every chunk verified.
func (b *BackupService) decryptToTemp(src string) (*os.File, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, httpx.NotFound("backup")
	}
	defer in.Close()
	dr, err := NewDecryptReader(in, b.passphrase)
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(b.dir, restorePrefix+"*")
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*os.File, error) {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, e
	}
	if err := tmp.Chmod(0o600); err != nil {
		return fail(err)
	}
	if _, err := io.Copy(tmp, dr); err != nil {
		return fail(err)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return fail(err)
	}
	return tmp, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
