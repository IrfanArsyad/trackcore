package history

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/httpx"
)

// History export (TC-08-005): gpx, kml, csv, geojson.

// Export formats.
var exportFormats = map[string]struct{ contentType, ext string }{
	"gpx":     {"application/gpx+xml", "gpx"},
	"kml":     {"application/vnd.google-earth.kml+xml", "kml"},
	"csv":     {"text/csv; charset=utf-8", "csv"},
	"geojson": {"application/geo+json", "geojson"},
}

// ExportFile is a prepared export.
type ExportFile struct {
	ContentType string
	FileName    string
	Points      int
	write       func(w io.Writer) error
}

// Render streams the export.
func (f *ExportFile) Render(w io.Writer) error { return f.write(w) }

func encodeCursor(c contracts.Cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeCursor parses an opaque keyset cursor.
func DecodeCursor(s string) (*contracts.Cursor, error) {
	if s == "" {
		return nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) > 256 {
		return nil, httpx.Invalid("cursor", "invalid cursor")
	}
	var c contracts.Cursor
	if err := json.Unmarshal(b, &c); err != nil || c.FixTime.IsZero() {
		return nil, httpx.Invalid("cursor", "invalid cursor")
	}
	c.FixTime = c.FixTime.UTC()
	return &c, nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// Export loads every position of the range (bounded by MaxExportPoints)
// and prepares the file. Exceeding the bound is a validation error so a
// truncated file is never delivered silently.
func (s *Service) Export(ctx context.Context, device uuid.UUID, from, to time.Time, format string) (*ExportFile, error) {
	f, ok := exportFormats[strings.ToLower(format)]
	if !ok {
		return nil, httpx.Invalid("format", "must be gpx, kml, csv or geojson")
	}
	p, info, err := s.authorize(ctx, device)
	if err != nil {
		return nil, err
	}
	if err := s.checkRange(from, to); err != nil {
		return nil, err
	}
	var all []contracts.Position
	var cursor *contracts.Cursor
	page := s.d.Tracking.MaxPageSize
	for {
		ps, err := s.d.Positions.Range(ctx, p.TenantID, device, from, to, page, cursor)
		if err != nil {
			return nil, err
		}
		all = append(all, ps...)
		if len(all) > s.d.MaxExportPoints {
			return nil, httpx.Invalid("to", fmt.Sprintf("export exceeds %d positions; narrow the time range", s.d.MaxExportPoints))
		}
		if len(ps) < page {
			break
		}
		last := ps[len(ps)-1]
		cursor = &contracts.Cursor{FixTime: last.FixTime, ID: last.ID}
	}
	base := unsafeName.ReplaceAllString(info.UniqueID, "_")
	if base == "" || base == "_" {
		base = device.String()
	}
	name := fmt.Sprintf("route-%s-%s.%s", base, from.UTC().Format("20060102T150405Z"), f.ext)
	out := &ExportFile{ContentType: f.contentType, FileName: name, Points: len(all)}
	format = strings.ToLower(format)
	out.write = func(w io.Writer) error {
		bw := bufio.NewWriterSize(w, 64<<10)
		var err error
		switch format {
		case "gpx":
			err = writeGPX(bw, info, all)
		case "kml":
			err = writeKML(bw, info, all, from, to)
		case "csv":
			err = writeCSV(bw, info, all)
		case "geojson":
			err = writeGeoJSON(bw, info, all, from, to)
		}
		if err != nil {
			return err
		}
		return bw.Flush()
	}
	return out, nil
}

func ff(v float64, prec int) string { return strconv.FormatFloat(v, 'f', prec, 64) }

func xmlText(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// writeGPX writes GPX 1.1 (speed/course as TrackCore extensions, as GPX
// 1.1 removed them from trkpt).
func writeGPX(w io.Writer, dev contracts.DeviceInfo, ps []contracts.Position) error {
	if _, err := io.WriteString(w, xml.Header+`<gpx version="1.1" creator="TrackCore" xmlns="http://www.topografix.com/GPX/1/1" xmlns:tc="https://trackcore.dev/gpx/1">`+"\n"); err != nil {
		return err
	}
	fmt.Fprintf(w, "<trk><name>%s</name><trkseg>\n", xmlText(dev.Name))
	for _, p := range ps {
		fmt.Fprintf(w, `<trkpt lat="%s" lon="%s"><ele>%s</ele><time>%s</time><extensions><tc:speed>%s</tc:speed><tc:course>%s</tc:course></extensions></trkpt>`+"\n",
			ff(p.Latitude, 7), ff(p.Longitude, 7), ff(p.Altitude, 1), p.FixTime.UTC().Format(time.RFC3339Nano), ff(p.Speed, 2), ff(p.Course, 1))
	}
	_, err := io.WriteString(w, "</trkseg></trk></gpx>\n")
	return err
}

// writeKML writes a LineString placemark plus a gx:Track with times.
func writeKML(w io.Writer, dev contracts.DeviceInfo, ps []contracts.Position, from, to time.Time) error {
	fmt.Fprintf(w, xml.Header+`<kml xmlns="http://www.opengis.net/kml/2.2" xmlns:gx="http://www.google.com/kml/ext/2.2"><Document><name>%s</name>`+"\n", xmlText(dev.Name))
	fmt.Fprintf(w, "<Placemark><name>%s</name><TimeSpan><begin>%s</begin><end>%s</end></TimeSpan><LineString><extrude>1</extrude><tessellate>1</tessellate><altitudeMode>absolute</altitudeMode><coordinates>",
		xmlText(from.UTC().Format(time.RFC3339)+" - "+to.UTC().Format(time.RFC3339)), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	for i, p := range ps {
		if i > 0 {
			io.WriteString(w, " ")
		}
		io.WriteString(w, ff(p.Longitude, 7)+","+ff(p.Latitude, 7)+","+ff(p.Altitude, 1))
	}
	io.WriteString(w, "</coordinates></LineString></Placemark>\n<Placemark><name>track</name><gx:Track>")
	for _, p := range ps {
		io.WriteString(w, "<when>"+p.FixTime.UTC().Format(time.RFC3339Nano)+"</when>")
	}
	for _, p := range ps {
		io.WriteString(w, "<gx:coord>"+ff(p.Longitude, 7)+" "+ff(p.Latitude, 7)+" "+ff(p.Altitude, 1)+"</gx:coord>")
	}
	_, err := io.WriteString(w, "</gx:Track></Placemark></Document></kml>\n")
	return err
}

// csvSafe neutralises spreadsheet formula injection (CWE-1236): cells that
// start with = + - @ tab or CR are prefixed with a single quote.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func writeCSV(w io.Writer, dev contracts.DeviceInfo, ps []contracts.Position) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"id", "device", "fixTime", "deviceTime", "serverTime", "valid", "latitude", "longitude",
		"altitude", "speed", "course", "accuracy", "distance", "totalDistance", "address", "attributes"}); err != nil {
		return err
	}
	name := csvSafe(dev.Name)
	for _, p := range ps {
		addr := ""
		if p.Address != nil {
			addr = *p.Address
		}
		attrs, _ := json.Marshal(p.Attributes)
		rec := []string{strconv.FormatInt(p.ID, 10), name, p.FixTime.UTC().Format(time.RFC3339Nano),
			p.DeviceTime.UTC().Format(time.RFC3339Nano), p.ServerTime.UTC().Format(time.RFC3339Nano), strconv.FormatBool(p.Valid),
			ff(p.Latitude, 7), ff(p.Longitude, 7), ff(p.Altitude, 1), ff(p.Speed, 2), ff(p.Course, 1), ff(p.Accuracy, 1),
			ff(p.Distance, 2), ff(p.TotalDistance, 2), csvSafe(addr), csvSafe(string(attrs))}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func writeGeoJSON(w io.Writer, dev contracts.DeviceInfo, ps []contracts.Position, from, to time.Time) error {
	coords := make([][]float64, len(ps))
	times := make([]string, len(ps))
	speeds := make([]float64, len(ps))
	for i, p := range ps {
		coords[i] = []float64{p.Longitude, p.Latitude, p.Altitude}
		times[i] = p.FixTime.UTC().Format(time.RFC3339Nano)
		speeds[i] = p.Speed
	}
	features := []any{}
	props := map[string]any{"deviceId": dev.ID, "name": dev.Name, "from": from.UTC(), "to": to.UTC(),
		"coordTimes": times, "speeds": speeds}
	switch len(ps) {
	case 0:
	case 1: // a LineString needs two positions (RFC 7946 §3.1.4)
		features = append(features, map[string]any{"type": "Feature", "properties": props,
			"geometry": map[string]any{"type": "Point", "coordinates": coords[0]}})
	default:
		features = append(features, map[string]any{"type": "Feature", "properties": props,
			"geometry": map[string]any{"type": "LineString", "coordinates": coords}})
	}
	fc := map[string]any{"type": "FeatureCollection", "features": features}
	return json.NewEncoder(w).Encode(fc)
}
