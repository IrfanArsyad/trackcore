package assistant

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestWebToolLabelsMatchServerTools guards the web assistant's tool activity
// labels (web/src/modules/assistant/locales.ts, assistant.tools.names) against
// drift from the real tool names: every server tool has a label in both
// locales and no label names a tool that does not exist.
func TestWebToolLabelsMatchServerTools(t *testing.T) {
	path := filepath.Join("..", "..", "..", "web", "src", "modules", "assistant", "locales.ts")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("web sources not available: %v", err)
	}
	var want []string
	for _, s := range toolSpecs() {
		want = append(want, s.Name)
	}
	sort.Strings(want)

	blocks := regexp.MustCompile(`(?s)names:\s*\{(.*?)\}`).FindAllStringSubmatch(string(raw), -1)
	if len(blocks) != 2 {
		t.Fatalf("expected tools.names blocks for en and id, found %d", len(blocks))
	}
	key := regexp.MustCompile(`(?m)^\s*([a-z_]+):`)
	for i, b := range blocks {
		var got []string
		for _, m := range key.FindAllStringSubmatch(b[1], -1) {
			got = append(got, m[1])
		}
		sort.Strings(got)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("locale block %d tool labels\n got %v\nwant %v", i, got, want)
		}
	}
}
