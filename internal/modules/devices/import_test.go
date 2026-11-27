package devices

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

func TestCSVEscapeRoundTrip(t *testing.T) {
	for _, v := range []string{"+6281234567", "=HYPERLINK(\"x\")", "-5", "@cmd", "\tx", "plain", "", "'quoted", "'"} {
		if got := csvUnescape(csvSafe(v)); got != v {
			t.Fatalf("round trip %q → %q → %q", v, csvSafe(v), got)
		}
	}
	if csvSafe("=1+1") != "'=1+1" {
		t.Fatal("export must keep guarding formulas")
	}
	if csvUnescape("'abc") != "'abc" {
		t.Fatal("a quote not followed by a formula trigger is data")
	}
}

// Export → import must round-trip: guarded phone numbers, group ids, and
// identical rows are reported as unchanged (TC devices import).
func TestImportExportRoundTripAndUnchanged(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	g, err := s.CreateGroup(ctx, GroupInput{Name: sp("Fleet A")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, DeviceInput{UniqueID: sp("rt-1"), Name: sp("Truck 1"), Phone: sp("+6281234567"),
		GroupID: Optional[uuid.UUID]{Set: true, Value: &g.ID}, Category: sp("pickup")}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	handler{s: s}.exportDevices(rec, httptest.NewRequest("GET", "/devices/export", nil).WithContext(ctx))
	exported := rec.Body.String()
	if !strings.Contains(exported, "'+6281234567") || !strings.Contains(exported, g.ID.String()) {
		t.Fatalf("export: %s", exported)
	}
	for _, dry := range []bool{true, false} {
		rep, err := s.Import(ctx, strings.NewReader(exported), dry)
		if err != nil || rep.Unchanged != 1 || rep.Updated != 0 || rep.Created != 0 || rep.Errors != 0 || rep.Rows[0].Status != "unchanged" {
			t.Fatalf("re-import (dry=%v) of an unmodified export: %+v %v", dry, rep, err)
		}
	}
	items, _, _ := s.List(ctx, ListFilter{UniqueID: "rt-1", Page: httpx.Page{Limit: 1}})
	if items[0].Phone != "+6281234567" {
		t.Fatalf("phone mangled: %q", items[0].Phone)
	}
	// a changed column is an update; the guard prefix is removed on import
	rep, err := s.Import(ctx, strings.NewReader("uniqueId,phone\nrt-1,'+6299\n"), false)
	if err != nil || rep.Updated != 1 {
		t.Fatalf("update: %+v %v", rep, err)
	}
	items, _, _ = s.List(ctx, ListFilter{UniqueID: "rt-1", Page: httpx.Page{Limit: 1}})
	if items[0].Phone != "+6299" {
		t.Fatalf("phone not unescaped: %q", items[0].Phone)
	}
}

func TestImportGroupByName(t *testing.T) {
	s, acc, ta, tb := setup(t)
	ctx := asAdmin(ta)
	g, _ := s.CreateGroup(ctx, GroupInput{Name: sp("Fleet A")})
	_, _ = s.CreateGroup(ctx, GroupInput{Name: sp("Twin")})
	_, _ = s.CreateGroup(ctx, GroupInput{Name: sp("twin")})
	gb, _ := s.CreateGroup(asAdmin(tb), GroupInput{Name: sp("Other tenant")})
	csvData := "uniqueId,name,groupId\n" +
		"gn-1,One, fleet a \n" + // by name, case-insensitive
		"gn-2,Two," + g.ID.String() + "\n" + // by id (export format)
		"gn-3,Three,Twin\n" + // ambiguous
		"gn-4,Four,Nope\n" + // unknown
		"gn-5,Five," + gb.ID.String() + "\n" + // other tenant's group id
		"gn-6,Six,Other tenant\n" // other tenant's group name
	rep, err := s.Import(ctx, strings.NewReader(csvData), false)
	if err != nil || rep.Created != 2 || rep.Errors != 4 {
		t.Fatalf("report: %+v %v", rep, err)
	}
	if !strings.Contains(rep.Rows[2].Message, "several groups") || !strings.Contains(rep.Rows[3].Message, "not found") ||
		!strings.Contains(rep.Rows[4].Message, "not found") || !strings.Contains(rep.Rows[5].Message, "not found") {
		t.Fatalf("messages: %+v", rep.Rows)
	}
	// structured diagnostics for client-side localisation
	if r := rep.Rows[2]; r.Code != "validation_failed" || len(r.Fields) != 1 || r.Fields[0].Field != "groupId" ||
		r.Fields[0].Message != "several groups have this name, use the group id" || r.Message != "groupId: "+r.Fields[0].Message {
		t.Fatalf("structured row error: %+v", r)
	}
	items, _, _ := s.List(ctx, ListFilter{GroupID: &g.ID, Page: httpx.Page{Limit: 10}})
	if len(items) != 2 {
		t.Fatalf("devices in group: %d", len(items))
	}
	// a non-admin only resolves groups it can see
	op := &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleOperator, DeviceLimit: -1}
	rep, _ = s.Import(auth.WithPrincipal(ctx, op), strings.NewReader("uniqueId,name,groupId\ngn-7,Seven,Fleet A\n"), true)
	if rep.Errors != 1 {
		t.Fatalf("invisible group resolved: %+v", rep)
	}
	acc.link(op.UserID, auth.ObjGroup, g.ID)
	rep, _ = s.Import(auth.WithPrincipal(ctx, op), strings.NewReader("uniqueId,name,groupId\ngn-7,Seven,Fleet A\n"), true)
	if rep.Created != 1 {
		t.Fatalf("visible group not resolved: %+v", rep)
	}
}

// Identifiers registered in another tenant (or invisible in this one) are
// conflicts in the dry run too, without revealing the owner.
func TestImportIdentifierTakenElsewhere(t *testing.T) {
	s, _, ta, tb := setup(t)
	if _, err := s.Create(asAdmin(tb), DeviceInput{UniqueID: sp("taken-1"), Name: sp("Secret B device")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(asAdmin(ta), DeviceInput{UniqueID: sp("own-1"), Name: sp("A device")}); err != nil {
		t.Fatal(err)
	}
	op := &auth.Principal{UserID: uuid.New(), TenantID: ta, Role: auth.RoleOperator, DeviceLimit: -1}
	csvData := "uniqueId,name\ntaken-1,Mine\nown-1,Mine too\nfree-1,Free\n"
	for _, dry := range []bool{true, false} {
		rep, err := s.Import(auth.WithPrincipal(asAdmin(ta), op), strings.NewReader(csvData), dry)
		if err != nil || rep.Errors != 2 || rep.Created != 1 {
			t.Fatalf("dry=%v report: %+v %v", dry, rep, err)
		}
		for _, r := range rep.Rows[:2] {
			if r.Status != "error" || r.Message != errIdentifierTaken || r.Code != "conflict" || r.DeviceID != nil {
				t.Fatalf("dry=%v conflict row: %+v", dry, r)
			}
			if strings.Contains(r.Message, "Secret") || strings.Contains(r.Message, tb.String()) {
				t.Fatalf("leaked other-tenant details: %+v", r)
			}
		}
	}
}

// The register-unknown name becomes the device name (empty = identifier).
func TestRegisterUnknownUsesName(t *testing.T) {
	s, _, ta, _ := setup(t)
	ref, err := s.RegisterUnknown(context.Background(), ta, "unk-1", "gt06", " Ghost truck ")
	if err != nil || ref.Name != "Ghost truck" {
		t.Fatalf("named: %+v %v", ref, err)
	}
	ref, err = s.RegisterUnknown(context.Background(), ta, "unk-2", "gt06", "")
	if err != nil || ref.Name != "unk-2" {
		t.Fatalf("unnamed: %+v %v", ref, err)
	}
}

// Failed rows carry the error code and field errors next to the English
// message; internal error texts never reach the report.
func TestImportRowErrorsAreStructured(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := asAdmin(ta)
	csvData := "uniqueId,name,disabled,attributes\n" +
		"st-1,One,maybe,\n" + // bad boolean
		"st-2,,false,\n" + // name required on create
		"st-3,Three,false,[1]\n" + // attributes not an object
		"st-4,\"Fo\"ur,false,\n" // malformed CSV quoting
	rep, err := s.Import(ctx, strings.NewReader(csvData), true)
	if err != nil || rep.Errors != 4 {
		t.Fatalf("report: %+v %v", rep, err)
	}
	want := []struct{ code, field, msg string }{
		{"validation_failed", "disabled", "must be true or false"},
		{"validation_failed", "name", "required"},
		{"validation_failed", "attributes", "must be a JSON object"},
		{"bad_request", "", errMalformedRow},
	}
	for i, w := range want {
		r := rep.Rows[i]
		if r.Status != "error" || r.Code != w.code {
			t.Fatalf("row %d: %+v", i, r)
		}
		if w.field == "" {
			if r.Message != w.msg || len(r.Fields) != 0 {
				t.Fatalf("row %d: %+v", i, r)
			}
			continue
		}
		if len(r.Fields) != 1 || r.Fields[0].Field != w.field || r.Fields[0].Message != w.msg || r.Message != w.field+": "+w.msg {
			t.Fatalf("row %d fields: %+v", i, r)
		}
	}
}
