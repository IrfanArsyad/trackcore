package commands

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// localeBlocks returns the keys of every `<name>: { ... }` block (en, id) in
// web/src/modules/commands/locales.ts.
func localeBlocks(t *testing.T, name string) [][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "modules", "commands", "locales.ts"))
	if err != nil {
		t.Skipf("web sources not available: %v", err)
	}
	blocks := regexp.MustCompile(`(?s)\n    `+name+`: \{(.*?)\n    \}`).FindAllStringSubmatch(string(raw), -1)
	if len(blocks) != 2 {
		t.Fatalf("expected %s blocks for en and id, found %d", name, len(blocks))
	}
	key := regexp.MustCompile(`(?m)^\s*([A-Za-z_]+):`)
	var out [][]string
	for _, b := range blocks {
		var keys []string
		for _, m := range key.FindAllStringSubmatch(b[1], -1) {
			keys = append(keys, m[1])
		}
		sort.Strings(keys)
		out = append(out, keys)
	}
	return out
}

func checkKeys(t *testing.T, block string, want []string) {
	t.Helper()
	sort.Strings(want)
	for i, got := range localeBlocks(t, block) {
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("commands.%s (locale block %d)\n got %v\nwant %v", block, i, got, want)
		}
	}
}

// TestWebLabelsMatchCatalog keeps the web labels for command types,
// attribute keys and safe-state reason codes in sync with the server so no
// raw identifier is ever shown to users.
func TestWebLabelsMatchCatalog(t *testing.T) {
	var types []string
	keys := map[string]bool{}
	for _, ti := range AllTypes() {
		types = append(types, ti.Type)
		for _, a := range ti.Attributes {
			keys[a.Key] = true
		}
	}
	for _, a := range commonAttrs {
		keys[a.Key] = true
	}
	checkKeys(t, "types", types)
	var params []string
	for k := range keys {
		params = append(params, k)
	}
	checkKeys(t, "params", params)
	checkKeys(t, "unsafeReasons", []string{ReasonPositionSourceUnavailable, ReasonPositionUnavailable, ReasonNoPosition,
		ReasonPositionStale, "position_stale_no_time", ReasonPositionFuture, ReasonPositionInvalid, ReasonPositionOutdated, ReasonDeviceMoving})
}
