package identity

import (
	"encoding/json"
	"testing"

	"trackcore/internal/core/httpx"
)

func TestMarkerStyleAndGrayscalePreferences(t *testing.T) {
	var p Preferences
	if err := json.Unmarshal([]byte(`{"markerStyle":"icon","mapGrayscale":false,"mapLayer":"vivid"}`), &p); err != nil {
		t.Fatal(err)
	}
	var v httpx.Validation
	p.Validate(&v, "preferences.")
	if v.Err() != nil || p.MapGrayscale == nil || *p.MapGrayscale || p.MarkerStyle != "icon" {
		t.Fatalf("valid preferences rejected: %v %+v", v.Err(), p)
	}
	if m := p.Map(); m["mapGrayscale"] != false || m["markerStyle"] != "icon" {
		t.Fatalf("explicit false must survive the round trip: %v", m)
	}
	bad := Preferences{MarkerStyle: "rocket"}
	var v2 httpx.Validation
	bad.Validate(&v2, "preferences.")
	if v2.Err() == nil {
		t.Fatal("unknown marker style accepted")
	}
}
