package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/database"
)

// Regression: offset pagination over a newest-first list duplicated rows when
// new audit entries arrived between page requests. Keyset (id) pagination
// must return every pre-existing row exactly once.
func TestAuditKeysetPaginationStableUnderInserts(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	insert := func(n int, prefix string) {
		err := e.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			for i := 0; i < n; i++ {
				if err := audit.Record(ctx, tx, audit.Entry{TenantID: e.ta, ActorType: "user", ActorID: uuid.New(),
					Action: "device.update", ObjectType: "device", ObjectID: fmt.Sprintf("%s-%d", prefix, i)}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	insert(7, "old")
	h := router(e)
	seen := map[string]int{}
	cursor := ""
	pages := 0
	for {
		path := "/api/v1/admin/audit?action=device.update&limit=3"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		resp, body := do(t, h, "admin", http.MethodGet, path, "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("page %d: %d %s", pages, resp.StatusCode, body)
		}
		var page struct {
			Items      []AuditEntry `json:"items"`
			NextCursor string       `json:"nextCursor"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
		for i := 1; i < len(page.Items); i++ {
			if page.Items[i].ID >= page.Items[i-1].ID {
				t.Fatalf("not newest first: %d then %d", page.Items[i-1].ID, page.Items[i].ID)
			}
		}
		for _, it := range page.Items {
			seen[it.ObjectID]++
		}
		pages++
		if pages == 1 {
			insert(5, "new") // arrive while the client pages
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
		if pages > 10 {
			t.Fatal("pagination does not terminate")
		}
	}
	for i := 0; i < 7; i++ {
		if n := seen[fmt.Sprintf("old-%d", i)]; n != 1 {
			t.Fatalf("old-%d seen %d times (seen=%v)", i, n, seen)
		}
	}
	for k, n := range seen {
		if len(k) > 3 && k[:3] == "new" {
			t.Fatalf("newer row %s (x%d) leaked into older pages", k, n)
		}
	}
	// malformed cursors are rejected
	for _, c := range []string{"bogus!", EncodeAuditCursor(0), "MTI"} {
		resp, _ := do(t, h, "admin", http.MethodGet, "/api/v1/admin/audit?cursor="+url.QueryEscape(c), "")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("cursor %q: want 422, got %d", c, resp.StatusCode)
		}
	}
	if id, err := ParseAuditCursor(EncodeAuditCursor(42)); err != nil || id != 42 {
		t.Fatalf("cursor round trip: %d %v", id, err)
	}
}
