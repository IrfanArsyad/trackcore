package calendars

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// TestWebCalendarLimitMatchesServer guards the web client's iCalendar size
// pre-check (web/src/modules/calendars/ical.ts, MAX_ICS_BYTES) against drift
// from the authoritative server limit MaxDataBytes.
func TestWebCalendarLimitMatchesServer(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "modules", "calendars", "ical.ts"))
	if err != nil {
		t.Skipf("web sources not available: %v", err)
	}
	m := regexp.MustCompile(`export const MAX_ICS_BYTES = (\d+) \* (\d+)`).FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatal("MAX_ICS_BYTES not found in ical.ts")
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	if a*b != MaxDataBytes {
		t.Fatalf("web MAX_ICS_BYTES = %d, server MaxDataBytes = %d", a*b, MaxDataBytes)
	}
}
