package admin

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"testing"

	"trackcore/internal/core/config"
)

// Every setting of the schema has a localised label in the web UI: the key
// list in web/src/modules/admin/settingFieldKeys.ts (checked for en/id labels
// by settingsLabels.spec.ts) must equal DefaultSchema.
func TestSettingKeysHaveWebLabels(t *testing.T) {
	_, self, _, _ := runtime.Caller(0)
	path := filepath.Join(filepath.Dir(self), "..", "..", "..", "web", "src", "modules", "admin", "settingFieldKeys.ts")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("web sources not available: %v", err)
	}
	block := regexp.MustCompile(`(?s)SERVER_SETTING_KEYS = \[(.*?)\]`).FindSubmatch(b)
	if block == nil {
		t.Fatal("SERVER_SETTING_KEYS not found")
	}
	var web []string
	for _, m := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(block[1], -1) {
		web = append(web, string(m[1]))
	}
	groups := map[string]bool{}
	var server []string
	for _, d := range DefaultSchema(config.Default()) {
		server = append(server, d.Key)
		groups[d.Group] = true
	}
	sort.Strings(web)
	sort.Strings(server)
	if len(web) != len(server) {
		t.Fatalf("settingFieldKeys.ts lists %d keys, schema has %d:\nweb=%v\nserver=%v", len(web), len(server), web, server)
	}
	for i := range web {
		if web[i] != server[i] {
			t.Fatalf("settingFieldKeys.ts out of sync at %q vs %q", web[i], server[i])
		}
	}
	gblock := regexp.MustCompile(`SERVER_SETTING_GROUPS = \[(.*?)\]`).FindSubmatch(b)
	if gblock == nil {
		t.Fatal("SERVER_SETTING_GROUPS not found")
	}
	for g := range groups {
		if !regexp.MustCompile(`'` + regexp.QuoteMeta(g) + `'`).Match(gblock[1]) {
			t.Fatalf("group %q missing from SERVER_SETTING_GROUPS", g)
		}
	}
}
