package devices

import (
	"context"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
)

// tracking.registerUnknownCategory / registerUnknownGroup are applied to
// auto-registered devices; the group may be a UUID or an upstream numeric id
// and a missing group never blocks the registration.
func TestRegisterUnknownDefaults(t *testing.T) {
	s, _, ta, _ := setup(t)
	ctx := context.Background()
	var gid string
	var legacy int64
	if err := s.d.DB.Tx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO device_groups (tenant_id, name) VALUES ($1,'Auto') RETURNING id, legacy_id`, ta).Scan(&gid, &legacy)
	}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ uid, group, category, wantGroup, wantCategory string }{
		{"reg-uuid", gid, "truck", gid, "truck"},
		{"reg-legacy", strconv.FormatInt(legacy, 10), "", gid, ""},
		{"reg-missing", "999999", "not-a-category", "", ""},
	} {
		s.d.RegisterGroup, s.d.RegisterCategory = c.group, c.category
		ref, err := s.RegisterUnknown(ctx, ta, c.uid, "gt06", "")
		if err != nil {
			t.Fatalf("%s: %v", c.uid, err)
		}
		var group *string
		var category string
		if err := s.d.DB.ReadTx(ctx, database.Tenant(ta), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT group_id::text, category FROM devices WHERE tenant_id=$1 AND id=$2`, ta, ref.DeviceID).Scan(&group, &category)
		}); err != nil {
			t.Fatal(err)
		}
		got := ""
		if group != nil {
			got = *group
		}
		if got != c.wantGroup || category != c.wantCategory {
			t.Errorf("%s: group %q category %q, want %q %q", c.uid, got, category, c.wantGroup, c.wantCategory)
		}
	}
}
