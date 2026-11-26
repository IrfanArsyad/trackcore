package admin

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/module"
	"trackcore/internal/testutil/pgtest"
)

var cheapKDF = KDFParams{Time: 1, MemoryKiB: 64, Threads: 1}

func serverAdmin(tenant uuid.UUID) context.Context {
	p := pgtest.Admin(tenant)
	p.ServerAdmin = true
	return auth.WithPrincipal(context.Background(), p)
}

func tenantAdmin(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), pgtest.Admin(tenant))
}

func operator(tenant uuid.UUID) context.Context {
	return auth.WithPrincipal(context.Background(), &auth.Principal{UserID: uuid.New(), TenantID: tenant, Role: auth.RoleOperator})
}

type env struct {
	db *pgtest.DB
	m  *Module
	ta uuid.UUID
	tb uuid.UUID
}

func newEnv(t *testing.T, mutate func(*Deps)) env {
	t.Helper()
	db := pgtest.New(t)
	cfg := config.Default()
	cfg.Backup.Path = t.TempDir()
	cfg.Server.DataDir = t.TempDir()
	cfg.Backup.Passphrase.Value = "correct horse battery staple"
	d := Deps{DB: db.DB, Config: cfg, BackupKDF: &cheapKDF, Dumper: &fakeDumper{data: []byte("PGDMP fake archive")}, Version: "test"}
	if mutate != nil {
		mutate(&d)
	}
	return env{db: db, m: New(d), ta: db.Tenant(t, "A"), tb: db.Tenant(t, "B")}
}

// fakeDumper records restores and produces a fixed archive.
type fakeDumper struct {
	mu       sync.Mutex
	data     []byte
	dumpErr  error
	restored [][]byte
}

func (f *fakeDumper) Dump(_ context.Context, w io.Writer) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.dumpErr != nil {
		_, _ = w.Write([]byte("partial"))
		return f.dumpErr
	}
	_, err := io.Copy(w, bytes.NewReader(f.data))
	return err
}

func (f *fakeDumper) Restore(_ context.Context, r io.Reader) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	f.mu.Lock()
	f.restored = append(f.restored, b)
	f.mu.Unlock()
	return nil
}

// fakeModule is a registry entry with a static manifest.
type fakeModule struct {
	module.Base
	man module.Manifest
}

func (f fakeModule) Manifest() module.Manifest { return f.man }

func testRegistry(t *testing.T) *module.Registry {
	t.Helper()
	reg := module.NewRegistry(nil)
	reg.MustRegister(
		fakeModule{man: module.Manifest{ID: "platform", Version: "1", Required: true}},
		fakeModule{man: module.Manifest{ID: "devices", Version: "1", Required: true, Dependencies: []string{"platform"}}},
		fakeModule{man: module.Manifest{ID: "reports", Version: "1", Dependencies: []string{"devices"}}},
		fakeModule{man: module.Manifest{ID: "exports", Version: "1", Dependencies: []string{"reports"}}},
		fakeModule{man: module.Manifest{ID: "forwarding", Version: "1", Dependencies: []string{"devices"}}},
	)
	return reg
}

// fakeDevices implements contracts.DeviceDirectory for statistics.
type fakeDevices struct {
	contracts.DeviceDirectory
	byTenant map[uuid.UUID][]contracts.DeviceInfo
}

func (f fakeDevices) ListAll(_ context.Context, tenant uuid.UUID) ([]contracts.DeviceInfo, error) {
	return f.byTenant[tenant], nil
}

// fakeUsers implements contracts.UserDirectory for audit enrichment.
type fakeUsers struct {
	contracts.UserDirectory
	users map[uuid.UUID]contracts.UserInfo
}

func (f fakeUsers) GetUser(_ context.Context, tenant, id uuid.UUID) (contracts.UserInfo, error) {
	u, ok := f.users[id]
	if !ok || u.TenantID != tenant {
		return contracts.UserInfo{}, errors.New("not found")
	}
	return u, nil
}

func fixedNow(t time.Time) func() time.Time { return func() time.Time { return t } }

func authFrom(ctx context.Context) (*auth.Principal, bool) { return auth.FromContext(ctx) }
