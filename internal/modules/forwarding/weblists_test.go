package forwarding

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"trackcore/internal/core/contracts"
)

// readWeb reads a file of the embedded Vue app relative to the repository root.
func readWeb(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", filepath.FromSlash(rel)))
	if err != nil {
		t.Skipf("web sources not available: %v", err)
	}
	return string(b)
}

// tsList extracts the quoted strings of `export const <name> = [...]`.
func tsList(t *testing.T, src, name string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?s)export const ` + name + ` = \[(.*?)\]`).FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("%s not found", name)
	}
	var out []string
	for _, q := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(m[1], -1) {
		out = append(out, q[1])
	}
	sort.Strings(out)
	return out
}

func sorted(in ...string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

// The forwarder event-type filter (and the Activity filters) use the UI copy
// of contracts.EventTypes; delivery statuses/kinds are localised by value.
// This guard keeps those UI lists identical to the server registries.
func TestWebListsMatchServerRegistries(t *testing.T) {
	if got, want := tsList(t, readWeb(t, "modules/events/eventTypes.ts"), "EVENT_TYPES"), sorted(contracts.EventTypes...); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("web EVENT_TYPES drifted from contracts.EventTypes:\n web %v\n go  %v", got, want)
	}
	fwd := readWeb(t, "modules/forwarders/forwarder.ts")
	if got, want := tsList(t, fwd, "DELIVERY_STATUSES"), sorted(StatusSuccess, StatusFailure, StatusDead); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("DELIVERY_STATUSES %v, want %v", got, want)
	}
	if got, want := tsList(t, fwd, "DELIVERY_KINDS"), sorted(KindPosition, KindEvent, KindRaw); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("DELIVERY_KINDS %v, want %v", got, want)
	}
}
