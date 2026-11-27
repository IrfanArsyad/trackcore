package app

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"trackcore/internal/core/module"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/testutil/pgtest"
)

// Every scheduled job registered by any module (enabled or not) has a
// localised display name on the admin Jobs page: admin.jobNames.<id with .
// and - replaced by _> in both the en and id blocks of
// web/src/modules/admin/locales.ts (helpers.ts jobNameKey).
func TestEveryJobHasWebLabel(t *testing.T) {
	_, self, _, _ := runtime.Caller(0)
	src, err := os.ReadFile(filepath.Join(filepath.Dir(self), "..", "..", "web", "src", "modules", "admin", "locales.ts"))
	if err != nil {
		t.Skipf("web sources not available: %v", err)
	}
	blocks := regexp.MustCompile(`(?s)\n    jobNames: \{(.*?)\n    \},`).FindAllSubmatch(src, -1)
	if len(blocks) != 2 {
		t.Fatalf("expected an en and an id jobNames block in admin/locales.ts, found %d", len(blocks))
	}
	keyRe := regexp.MustCompile(`(?m)^\s*"?([A-Za-z0-9_]+)"?:\s*'`)
	labels := make([]map[string]bool, len(blocks))
	for i, b := range blocks {
		labels[i] = map[string]bool{}
		for _, m := range keyRe.FindAllSubmatch(b[1], -1) {
			labels[i][string(m[1])] = true
		}
	}

	db := pgtest.New(t)
	cfg := testConfig(t, db.DSN)
	// enable the configuration-dependent jobs too
	cfg.Backup.Schedule.Duration = 24 * time.Hour
	cfg.Backup.Passphrase.Value = "job-label-test-passphrase-0123456789"
	cfg.Geocoder.Enabled = true
	a, err := Open(context.Background(), cfg, quietLog(), foundation.Build{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	order, err := a.Registry.Order()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, id := range order {
		m, _ := a.Registry.Get(id)
		if p, ok := m.(module.JobProvider); ok {
			for _, j := range p.Jobs() {
				names = append(names, j.Name)
			}
		}
	}
	sort.Strings(names)
	if len(names) < 15 {
		t.Fatalf("expected at least 20 registered jobs, found %v", names)
	}
	for _, n := range names {
		key := strings.NewReplacer(".", "_", "-", "_").Replace(n)
		for i, lang := range []string{"en", "id"} {
			if !labels[i][key] {
				t.Errorf("job %q has no %s label admin.jobNames.%s in web/src/modules/admin/locales.ts", n, lang, key)
			}
		}
	}
}
