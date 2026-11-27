package media

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"testing"

	"trackcore/internal/core/config"
)

// GET /media/limits exposes upload constraints to every authenticated user
// (client-side validation) while /media/usage stays tenant-admin only.
func TestLimitsForEveryAuthenticatedUser(t *testing.T) {
	e := setup(t, config.MediaConfig{MaxFileBytes: 3 << 20, TenantQuotaBytes: 1 << 30, RetentionDays: 30})
	h := newRouter(e)
	get := func(as, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Test-As", as)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for _, as := range []string{"viewer", "operator", "admin", "otherTenant"} {
		w := get(as, "/media/limits")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", as, w.Code, w.Body)
		}
		var l Limits
		if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		if l.MaxFileBytes != 3<<20 || l.RetentionDays != 30 || !l.QuotaLimited || len(l.ContentTypes) != len(AllowedTypes) ||
			!sort.StringsAreSorted(l.ContentTypes) || !sort.StringsAreSorted(l.Extensions) ||
			!slices.Contains(l.Extensions, "jpg") || !slices.Contains(l.Extensions, "jpeg") || len(l.Extensions) <= len(AllowedTypes) {
			t.Fatalf("%s: limits %+v", as, l)
		}
		if containsKey(w.Body.Bytes(), "quotaBytes") || containsKey(w.Body.Bytes(), "bytes") {
			t.Fatalf("%s: quota value exposed: %s", as, w.Body)
		}
	}
	if w := get("", "/media/limits"); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", w.Code)
	}
	// usage stays admin-only
	if w := get("viewer", "/media/usage"); w.Code != http.StatusForbidden {
		t.Fatalf("viewer usage: %d", w.Code)
	}
	if w := get("admin", "/media/usage"); w.Code != http.StatusOK {
		t.Fatalf("admin usage: %d", w.Code)
	}
}

func containsKey(b []byte, key string) bool {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	_, ok := m[key]
	return ok
}
