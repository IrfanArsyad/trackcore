package reports

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
)

// TC-21-008: CSV formula-injection neutralisation, unit conversion, timezone.
func TestCSVExportInjectionUnitsTimezone(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "=HYPERLINK(\"http://evil\")", nil)
	addr := "@SUM(1+1)"
	p := e.pos.add(a, t0.Add(time.Hour), -6.2, 106.8167, 10, nil) // 10 m/s = 36 km/h
	e.pos.mu.Lock()
	e.pos.pos[0].Address = &addr
	e.pos.pos[0].TotalDistance = 12345
	e.pos.mu.Unlock()
	_ = p
	in := rng(a.ID)
	in.Timezone = "Asia/Jakarta"
	rep, prefs, err := e.s.Run(asP(admin(e.ta)), KindRoute, in)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Render(&buf, rep, FormatCSV, prefs); err != nil {
		t.Fatal(err)
	}
	recs, err := csv.NewReader(&buf).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	hdr, row := recs[0], recs[1]
	if hdr[0] != "Device" || hdr[5] != "Speed (km/h)" || hdr[9] != "Odometer (km)" {
		t.Fatalf("headers: %v", hdr)
	}
	if !strings.HasPrefix(row[0], "'=") || !strings.HasPrefix(row[7], "'@") {
		t.Fatalf("formula injection not neutralised: %q %q", row[0], row[7])
	}
	if row[1] != "2026-11-01 08:00:00" { // 01:00Z in WIB
		t.Fatalf("timezone formatting: %q", row[1])
	}
	if row[2] != "-6.2" || row[5] != "36" || row[9] != "12.345" {
		t.Fatalf("numeric cells: lat %q speed %q odo %q", row[2], row[5], row[9])
	}
	if sanitizeCell("-x") != "'-x" || sanitizeCell("\tcmd") != "'\tcmd" || sanitizeCell("ok") != "ok" {
		t.Fatal("sanitizeCell")
	}
}

// TC-21-008: XLSX localized headers (id) and user units (mph, mi) parse back.
func TestXLSXLocalizedExport(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Truk 1", nil)
	e.trips.trips = append(e.trips.trips, tripFixture(a.ID))
	p := admin(e.ta)
	p.Language = "id-ID"
	e.users.prefs[p.UserID] = map[string]any{"speedUnit": "mph", "distanceUnit": "mi", "volumeUnit": "usGal"}
	rep, prefs, err := e.s.Run(asP(p), KindTrips, rng(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if prefs.Language != "id" || prefs.SpeedUnit != "mph" {
		t.Fatalf("prefs: %+v", prefs)
	}
	var buf bytes.Buffer
	if err := Render(&buf, rep, FormatXLSX, prefs); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.GetSheetName(0) != "Perjalanan" {
		t.Fatalf("sheet name: %q", f.GetSheetName(0))
	}
	rows, err := f.GetRows("Perjalanan")
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows: %v %v", rows, err)
	}
	hdr := rows[1]
	if hdr[0] != "Perangkat" || hdr[7] != "Jarak (mil)" || hdr[9] != "Kecepatan maksimum (mil/j)" || hdr[11] != "Bahan bakar terpakai (galon AS)" {
		t.Fatalf("localized headers: %v", hdr)
	}
	dist, _ := f.GetCellValue("Perjalanan", "H3", excelize.Options{RawCellValue: true})
	if dist != "10" { // 16093.44 m
		t.Fatalf("distance in miles: %q", dist)
	}
	start, _ := f.GetCellValue("Perjalanan", "B3")
	if !strings.HasPrefix(start, "2026-11-01 01:00") {
		t.Fatalf("time cell: %q", start)
	}
	dur, _ := f.GetCellValue("Perjalanan", "K3")
	if dur != "1:30:00" {
		t.Fatalf("duration cell: %q", dur)
	}
}

func TestUnitConversions(t *testing.T) {
	if v := ConvertSpeed(1852.0/3600, "kn"); v < 0.9999 || v > 1.0001 {
		t.Fatalf("kn: %v", v)
	}
	if ConvertDistance(1852, "nmi") != 1 || ConvertDistance(1609.344, "mi") != 1 || ConvertVolume(4.54609, "impGal") != 1 {
		t.Fatal("conversions")
	}
	if FormatDuration(3725) != "1:02:05" || FormatDuration(-60) != "-0:01:00" {
		t.Fatal("durations")
	}
	if Header(Column{"speed", ColSpeed}, Prefs{Language: "xx", SpeedUnit: "kn"}.normalized()) != "Speed (kn)" {
		t.Fatal("fallback language")
	}
}

// HTTP adapter: format handling, content disposition, error envelope.
func TestHandlerSyncReport(t *testing.T) {
	e := newEnv(nil)
	a := e.devs.add(e.ta, "Alpha", nil)
	e.pos.add(a, t0.Add(time.Hour), 1, 1, 1, nil)
	m := &Module{Service: e.s}
	r := chi.NewRouter()
	p := admin(e.ta)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		})
	})
	m.Routes(r)
	q := "deviceId=" + a.ID.String() + "&from=2026-11-01T00:00:00Z&to=2026-11-02T00:00:00Z"
	do := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w
	}
	w := do("/reports/route?" + q)
	var body struct {
		Kind  string           `json:"kind"`
		Items []map[string]any `json:"items"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Kind != "route" || len(body.Items) != 1 {
		t.Fatalf("json: %d %s", w.Code, w.Body.String())
	}
	w = do("/reports/route?format=csv&" + q)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "route-20261101-20261102.csv") {
		t.Fatalf("csv: %d %v", w.Code, w.Header())
	}
	w = do("/reports/route?format=xlsx&" + q)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "spreadsheetml") {
		t.Fatalf("xlsx: %d", w.Code)
	}
	if w = do("/reports/route?format=pdf&" + q); w.Code != 422 {
		t.Fatalf("bad format: %d", w.Code)
	}
	if w = do("/reports/nope?" + q); w.Code != 404 || !strings.Contains(w.Body.String(), "not_found") {
		t.Fatalf("bad kind: %d %s", w.Code, w.Body.String())
	}
	if w = do("/reports/route?deviceId=not-a-uuid&" + q); w.Code != 422 {
		t.Fatalf("bad uuid: %d", w.Code)
	}
}

func TestManifest(t *testing.T) {
	m := New(Deps{})
	mf := m.Manifest()
	if mf.ID != "reports" || mf.Required || len(mf.Dependencies) != 6 || len(m.Jobs()) != 3 {
		t.Fatalf("manifest: %+v", mf)
	}
}

func tripFixture(dev uuid.UUID) contracts.Trip {
	return contracts.Trip{DeviceID: dev, StartTime: t0.Add(time.Hour), EndTime: t0.Add(150 * time.Minute), Distance: 16093.44,
		AverageSpeed: 3, MaxSpeed: 20, Duration: 5400, SpentFuel: 3.785411784, DriverName: "Budi"}
}
