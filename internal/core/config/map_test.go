package config

import "testing"

// Fully offline sites: an explicit empty basemap list removes the built-in
// (internet) catalogue instead of falling back to it; clustering defaults on.
func TestMapBasemapsOfflineAndClustering(t *testing.T) {
	c := Default()
	if !c.Map.Clustering || len(c.Map.Basemaps) == 0 {
		t.Fatalf("defaults: clustering=%v basemaps=%d", c.Map.Clustering, len(c.Map.Basemaps))
	}
	if err := Parse([]byte("map:\n  tileUrl: http://tiles.lan/{z}/{x}/{y}.png\n  basemaps: []\n  clustering: false\n"), &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Map.Basemaps) != 0 || c.Map.Clustering || c.Map.TileURL != "http://tiles.lan/{z}/{x}/{y}.png" {
		t.Fatalf("offline map config: %+v", c.Map)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("offline map config invalid: %v", err)
	}
	// omitting the list keeps the catalogue
	d := Default()
	if err := Parse([]byte("map:\n  defaultZoom: 9\n"), &d); err != nil || len(d.Map.Basemaps) != len(DefaultBasemaps()) {
		t.Fatalf("omitted basemaps: %d %v", len(d.Map.Basemaps), err)
	}
}
