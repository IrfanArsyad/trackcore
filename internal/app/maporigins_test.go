package app

import (
	"context"
	"encoding/json"
	"testing"
)

type mapSettingsStub map[string]any

func (m mapSettingsStub) Get(_ context.Context, key string, dst any) (bool, error) {
	v, ok := m[key]
	if !ok {
		return false, nil
	}
	b, _ := json.Marshal(v)
	return true, json.Unmarshal(b, dst)
}
func (m mapSettingsStub) All(context.Context) (map[string]any, error) { return m, nil }

// Admin overrides of map.tileUrl/map.styleUrl extend the UI CSP (e.g. a
// local tile server on an offline site).
func TestMapSettingOriginsFollowAdminSettings(t *testing.T) {
	got := mapSettingOrigins(mapSettingsStub{"map.tileUrl": "http://tiles.lan:8080/{z}/{x}/{y}.png", "map.styleUrl": "https://styles.example.org/s.json"})
	want := map[string]bool{"http://tiles.lan:8080": true, "https://styles.example.org": true}
	if len(got) != 2 || !want[got[0]] || !want[got[1]] {
		t.Fatalf("origins: %v", got)
	}
	if got := mapSettingOrigins(mapSettingsStub{"map.tileUrl": ""}); len(got) != 0 {
		t.Fatalf("empty settings: %v", got)
	}
	if got := mapSettingOrigins(nil); got != nil {
		t.Fatalf("no settings store: %v", got)
	}
}
