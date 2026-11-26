package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"trackcore/internal/core/httpx"
)

func TestBackupCreateListDownloadDelete(t *testing.T) {
	archive := make([]byte, 3<<20+123)
	_, _ = rand.Read(archive)
	fd := &fakeDumper{data: archive}
	e := newEnv(t, func(d *Deps) { d.Dumper = fd })
	b := e.m.Backups
	sa := serverAdmin(e.ta)

	info, err := b.Create(sa)
	if err != nil {
		t.Fatal(err)
	}
	if !backupNameRe.MatchString(info.Name) || len(info.SHA256) != 64 {
		t.Fatalf("info: %+v", info)
	}
	p := filepath.Join(b.dir, info.Name)
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 || fi.Size() != info.Size {
		t.Fatalf("file: %v %v", fi, err)
	}
	ct, _ := os.ReadFile(p)
	if bytes.Contains(ct, archive[:64]) {
		t.Fatal("backup is not encrypted")
	}
	plain, err := open(ct, "correct horse battery staple")
	if err != nil || !bytes.Equal(plain, archive) {
		t.Fatalf("decrypt: %v", err)
	}
	list, err := b.List(sa)
	if err != nil || len(list) != 1 || list[0].SHA256 != info.SHA256 {
		t.Fatalf("list: %+v %v", list, err)
	}
	f, _, err := b.Open(sa, info.Name)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if !bytes.Equal(got, ct) {
		t.Fatal("download differs from file")
	}
	// same-second backups get a unique suffix
	second, err := b.Create(sa)
	if err != nil || second.Name == info.Name {
		t.Fatalf("second backup: %+v %v", second, err)
	}
	for _, bad := range []string{"../../etc/passwd", "trackcore-x.tcbk", info.Name + "/..", "..", info.Name + ".sha256", ""} {
		if _, _, err := b.Open(sa, bad); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("open %q: want not found, got %v", bad, err)
		}
		if err := b.Delete(sa, bad); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("delete %q: want not found, got %v", bad, err)
		}
		if _, err := b.Restore(sa, bad, RestorePhrase(bad)); !errors.Is(err, httpx.ErrNotFound) {
			t.Fatalf("restore %q: want not found, got %v", bad, err)
		}
	}
	if err := b.Delete(sa, info.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".sha256"); !os.IsNotExist(err) {
		t.Fatal("checksum file left behind")
	}
	if err := b.Delete(sa, info.Name); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("double delete: %v", err)
	}
	// authorization
	for _, ctx := range []context.Context{tenantAdmin(e.ta), operator(e.ta)} {
		if _, err := b.Create(ctx); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("create: %v", err)
		}
		if _, err := b.List(ctx); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("list: %v", err)
		}
		if _, _, err := b.Open(ctx, second.Name); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("open: %v", err)
		}
		if _, err := b.Restore(ctx, second.Name, RestorePhrase(second.Name)); !errors.Is(err, httpx.ErrForbidden) {
			t.Fatalf("restore: %v", err)
		}
	}
	if _, err := b.List(context.Background()); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous list: %v", err)
	}
	var n int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action LIKE 'backup.%' AND tenant_id IS NULL`).Scan(&n)
	if n != 4 { // 2 create, 1 download, 1 delete
		t.Fatalf("backup audit rows: %d", n)
	}
}

func TestBackupFailuresAndPruning(t *testing.T) {
	fd := &fakeDumper{dumpErr: errors.New("pg_dump: connection refused")}
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	e := newEnv(t, func(d *Deps) {
		d.Dumper = fd
		d.Config.Backup.Keep = 2
		d.Now = func() time.Time { return clock }
	})
	b := e.m.Backups
	sa := serverAdmin(e.ta)
	if _, err := b.Create(sa); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("dump failure: %v", err)
	}
	entries, _ := os.ReadDir(b.dir)
	if len(entries) != 0 {
		t.Fatalf("failed backup left files: %v", entries)
	}
	var failures int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action='backup.create' AND outcome='failure'`).Scan(&failures)
	if failures != 1 {
		t.Fatalf("failure not audited: %d", failures)
	}
	fd.dumpErr = nil
	fd.data = []byte("archive")
	var names []string
	for i := 0; i < 4; i++ {
		clock = clock.Add(time.Hour)
		info, err := b.Create(sa)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, info.Name)
	}
	// stale temp file from a crash is swept, fresh one kept
	stale := filepath.Join(b.dir, tmpPrefix+"stale")
	_ = os.WriteFile(stale, []byte("x"), 0o600)
	_ = os.Chtimes(stale, clock.Add(-48*time.Hour), clock.Add(-48*time.Hour))
	removed, err := b.Prune(context.Background())
	if err != nil || removed != 2 {
		t.Fatalf("prune: %d %v", removed, err)
	}
	list, _ := b.List(sa)
	if len(list) != 2 || list[0].Name != names[3] || list[1].Name != names[2] {
		t.Fatalf("kept wrong backups: %+v", list)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale temp file not removed")
	}
	// scheduled job = create + prune
	clock = clock.Add(time.Hour)
	if err := b.RunScheduled(context.Background()); err != nil {
		t.Fatal(err)
	}
	if list, _ = b.List(sa); len(list) != 2 {
		t.Fatalf("after scheduled run: %d", len(list))
	}
	// concurrency guard
	b.busy.Lock()
	if _, err := b.Create(sa); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("busy create: %v", err)
	}
	if _, err := b.Restore(sa, list[0].Name, RestorePhrase(list[0].Name)); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("busy restore: %v", err)
	}
	b.busy.Unlock()
	// missing passphrase is refused with a clear error
	np := newEnv(t, func(d *Deps) { d.Config.Backup.Passphrase.Value = "" })
	_, err = np.m.Backups.Create(serverAdmin(np.ta))
	if !errors.Is(err, httpx.ErrPrecondition) || !errors.Is(err, ErrNoPassphrase) {
		t.Fatalf("no passphrase: %v", err)
	}
	for _, j := range np.m.Jobs() {
		if j.Name == "admin.backup" {
			t.Fatal("scheduled backup registered without passphrase")
		}
	}
}

func TestBackupRestore(t *testing.T) {
	fd := &fakeDumper{data: []byte("PGDMP archive body")}
	e := newEnv(t, func(d *Deps) { d.Dumper = fd })
	b := e.m.Backups
	sa := serverAdmin(e.ta)
	info, err := b.Create(sa)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Restore(sa, info.Name, "RESTORE"); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("wrong phrase: %v", err)
	}
	if _, err := b.Restore(sa, info.Name, ""); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("empty phrase: %v", err)
	}
	if len(fd.restored) != 0 {
		t.Fatal("restore ran without confirmation")
	}
	res, err := b.Restore(sa, info.Name, RestorePhrase(info.Name))
	if err != nil || !res.RestartRequired || len(fd.restored) != 1 || string(fd.restored[0]) != "PGDMP archive body" {
		t.Fatalf("restore: %+v %v %q", res, err, fd.restored)
	}
	// tampered file: authentication fails before pg_restore is invoked
	p := filepath.Join(b.dir, info.Name)
	ct, _ := os.ReadFile(p)
	ct[len(ct)-1] ^= 0xff
	_ = os.WriteFile(p, ct, 0o600)
	if _, err := b.Restore(sa, info.Name, RestorePhrase(info.Name)); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("tampered restore: %v", err)
	}
	if len(fd.restored) != 1 {
		t.Fatal("tampered archive reached pg_restore")
	}
	entries, _ := os.ReadDir(b.dir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), restorePrefix) {
			t.Fatalf("plaintext temp left behind: %s", en.Name())
		}
	}
	// wrong passphrase on the server side
	b.passphrase = "other"
	_ = os.WriteFile(p, append(ct[:len(ct)-1:len(ct)-1], ct[len(ct)-1]^0xff), 0o600)
	if _, err := b.Restore(sa, info.Name, RestorePhrase(info.Name)); !errors.Is(err, httpx.ErrValidation) {
		t.Fatalf("wrong passphrase restore: %v", err)
	}
	var ok, failed int
	_ = e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE outcome='success'), count(*) FILTER (WHERE outcome='failure')
		FROM audit_log WHERE action='backup.restore'`).Scan(&ok, &failed)
	if ok != 1 || failed != 2 {
		t.Fatalf("restore audit: ok=%d failed=%d", ok, failed)
	}
}

// TestBackupRealRoundTrip exercises ExecDumper with the real pg_dump and
// pg_restore inside the PostGIS test container. Opt-in:
// TRACKCORE_TEST_DOCKER_PGDUMP=<container name> (e.g. trackcore-testdb).
func TestBackupRealRoundTrip(t *testing.T) {
	container := os.Getenv("TRACKCORE_TEST_DOCKER_PGDUMP")
	if container == "" {
		t.Skip("TRACKCORE_TEST_DOCKER_PGDUMP not set")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	var dsn string
	e := newEnv(t, nil)
	u, err := url.Parse(e.db.DSN)
	if err != nil {
		t.Fatal(err)
	}
	u.Host = "127.0.0.1:5432" // address inside the container
	dsn = u.String()
	bin := t.TempDir()
	for _, tool := range []string{"pg_dump", "pg_restore", "psql"} { // psql is found next to pg_restore
		script := "#!/bin/sh\nexec docker exec -i -e PGPASSWORD -e PGCONNECT_TIMEOUT " + container + " " + tool + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, tool), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	b := e.m.Backups
	b.dumper = ExecDumper{PgDump: filepath.Join(bin, "pg_dump"), PgRestore: filepath.Join(bin, "pg_restore"), DSN: dsn}
	ctx := context.Background()
	sa := serverAdmin(e.ta)
	e.db.Exec(t, `INSERT INTO server_settings (key, value) VALUES ('server.name', '"Before"')`)
	info, err := b.Create(sa)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size < 1024 {
		t.Fatalf("suspiciously small dump: %d", info.Size)
	}
	// diverge after the backup
	e.db.Exec(t, `UPDATE server_settings SET value='"After"' WHERE key='server.name'`)
	tc := e.db.Tenant(t, "created-after-backup")
	res, err := b.Restore(sa, info.Name, RestorePhrase(info.Name))
	if err != nil {
		t.Fatal(err)
	}
	if !res.RestartRequired {
		t.Fatal("restart not flagged")
	}
	var name string
	if err := e.db.Pool.QueryRow(ctx, `SELECT value #>> '{}' FROM server_settings WHERE key='server.name'`).Scan(&name); err != nil || name != "Before" {
		t.Fatalf("setting after restore: %q %v", name, err)
	}
	var n int
	_ = e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE id=$1`, tc).Scan(&n)
	if n != 0 {
		t.Fatal("tenant created after the backup survived the restore")
	}
	var restored string
	if ok, _ := e.m.Settings.Get(ctx, "server.name", &restored); !ok || restored != "Before" {
		t.Fatalf("settings cache not invalidated: %q", restored)
	}
	_ = e.db.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action='backup.restore' AND outcome='success'`).Scan(&n)
	if n != 1 {
		t.Fatalf("post-restore audit missing: %d", n)
	}
}
