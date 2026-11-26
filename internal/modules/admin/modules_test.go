package admin

import (
	"context"
	"errors"
	"testing"

	"trackcore/internal/core/httpx"
	"trackcore/internal/core/module"
)

func TestModulesEnableDisableDependencyValidation(t *testing.T) {
	reg := testRegistry(t)
	e := newEnv(t, func(d *Deps) {
		d.Registry = reg
		d.Config.Modules = map[string]bool{"forwarding": false}
	})
	if err := reg.StartAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	ms := e.m.Modules
	sa := serverAdmin(e.ta)

	list, err := ms.List(sa)
	if err != nil || len(list) != 5 {
		t.Fatalf("list: %d %v", len(list), err)
	}
	for _, m := range list {
		if m.ID == "forwarding" && (!m.PinnedByConfig || m.DesiredEnabled || !m.RestartRequired) {
			t.Fatalf("pinned module state: %+v", m)
		}
		if m.ID == "reports" && (!m.Running || !m.DesiredEnabled || len(m.Dependents) != 1) {
			t.Fatalf("reports state: %+v", m)
		}
	}

	if _, err := ms.SetEnabled(sa, "platform", false); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("required module disable: %v", err)
	}
	if _, err := ms.SetEnabled(sa, "reports", false); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("disable with enabled dependent: %v", err)
	}
	if _, err := ms.SetEnabled(sa, "nope", false); !errors.Is(err, httpx.ErrNotFound) {
		t.Fatalf("unknown module: %v", err)
	}
	if _, err := ms.SetEnabled(sa, "forwarding", true); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("pinned module: %v", err)
	}
	// disable the dependent first, then (pending restart) its dependency
	ch, err := ms.SetEnabled(sa, "exports", false)
	if err != nil || ch.Enabled || !ch.RestartRequired {
		t.Fatalf("disable exports: %+v %v", ch, err)
	}
	if ch, err = ms.SetEnabled(sa, "reports", false); err != nil || !ch.RestartRequired {
		t.Fatalf("disable reports after dependent: %+v %v", ch, err)
	}
	// enabling exports now fails: its dependency is desired-disabled
	if _, err := ms.SetEnabled(sa, "exports", true); !errors.Is(err, httpx.ErrConflict) {
		t.Fatalf("enable with disabled dependency: %v", err)
	}
	list, _ = ms.List(sa)
	for _, m := range list {
		if (m.ID == "reports" || m.ID == "exports") && (m.DesiredEnabled || !m.RestartRequired || !m.Running) {
			t.Fatalf("pending state: %+v", m)
		}
	}
	disabled, err := e.m.LoadDisabled(context.Background())
	if err != nil || len(disabled) != 3 || !disabled["reports"] || !disabled["exports"] || !disabled["forwarding"] {
		t.Fatalf("LoadDisabled: %v %v", disabled, err)
	}
	// the persisted set is valid for a fresh registry at the next start
	next := testRegistry(t)
	if err := next.SetDisabled(disabled); err != nil {
		t.Fatalf("SetDisabled on restart: %v", err)
	}
	// re-enabling in reverse order works and toggling back clears restartRequired
	if ch, err = ms.SetEnabled(sa, "reports", true); err != nil || ch.RestartRequired {
		t.Fatalf("re-enable reports: %+v %v", ch, err)
	}
	if _, err = ms.SetEnabled(sa, "exports", true); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action LIKE 'module.%' AND tenant_id IS NULL`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("module audit rows: %d %v", n, err)
	}
}

func TestModulesAuthorization(t *testing.T) {
	reg := testRegistry(t)
	e := newEnv(t, func(d *Deps) { d.Registry = reg })
	if _, err := e.m.Modules.List(context.Background()); !errors.Is(err, httpx.ErrUnauthenticated) {
		t.Fatalf("anonymous: %v", err)
	}
	if _, err := e.m.Modules.List(tenantAdmin(e.ta)); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin list: %v", err)
	}
	if _, err := e.m.Modules.SetEnabled(tenantAdmin(e.ta), "reports", false); !errors.Is(err, httpx.ErrForbidden) {
		t.Fatalf("tenant admin set: %v", err)
	}
	noReg := newEnv(t, nil)
	if _, err := noReg.m.Modules.List(serverAdmin(noReg.ta)); !errors.Is(err, httpx.ErrUnavailable) {
		t.Fatalf("no registry: %v", err)
	}
	var _ module.Module = e.m
}
