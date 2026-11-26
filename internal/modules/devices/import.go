package devices

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/httpx"
)

// CSV columns for bulk import/export.
var csvHeader = []string{"uniqueId", "name", "groupId", "phone", "model", "contact", "category", "disabled", "expirationTime", "attributes"}

// MaxImportRows bounds a single import.
const MaxImportRows = 10000

// Import upserts devices from CSV (header required). Rows are processed
// independently; dryRun validates without writing. Existing identifiers in
// the caller's visible set are updated; identifiers owned elsewhere fail.
func (s *Service) Import(ctx context.Context, r io.Reader, dryRun bool) (*ImportReport, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if !p.CanWriteDevices() {
		return nil, httpx.Forbidden("device modification not permitted for this account")
	}
	cr := csv.NewReader(io.LimitReader(r, 16<<20))
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, httpx.BadRequest("CSV header row required")
	}
	idx := map[string]int{}
	for i, h := range header {
		idx[strings.TrimSpace(strings.TrimPrefix(h, "\xef\xbb\xbf"))] = i
	}
	if _, ok := idx["uniqueId"]; !ok {
		return nil, httpx.Invalid("uniqueId", "CSV must contain a uniqueId column")
	}
	rep := &ImportReport{DryRun: dryRun, Rows: []ImportRow{}}
	for row := 2; ; row++ {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if row-1 > MaxImportRows {
			return nil, httpx.Invalid("file", fmt.Sprintf("at most %d rows per import", MaxImportRows))
		}
		ir := ImportRow{Row: row}
		if err != nil {
			ir.Status, ir.Message = "error", "malformed CSV row"
			rep.Errors++
			rep.Rows = append(rep.Rows, ir)
			continue
		}
		get := func(col string) (string, bool) {
			i, ok := idx[col]
			if !ok || i >= len(rec) {
				return "", false
			}
			return strings.TrimSpace(rec[i]), true
		}
		in, perr := rowInput(get)
		ir.UniqueID = str(in.UniqueID)
		if perr != nil {
			ir.Status, ir.Message = "error", perr.Error()
			rep.Errors++
			rep.Rows = append(rep.Rows, ir)
			continue
		}
		existing, lerr := s.findVisibleByUniqueID(ctx, ir.UniqueID)
		if lerr != nil {
			ir.Status, ir.Message = "error", lerr.Error()
			rep.Errors++
			rep.Rows = append(rep.Rows, ir)
			continue
		}
		create := existing == nil
		if verr := in.Validate(create); verr != nil {
			ir.Status, ir.Message = "error", validationMessage(verr)
			rep.Errors++
			rep.Rows = append(rep.Rows, ir)
			continue
		}
		if dryRun {
			if create {
				ir.Status = "created"
				rep.Created++
			} else {
				ir.Status, ir.DeviceID = "updated", &existing.ID
				rep.Updated++
			}
			rep.Rows = append(rep.Rows, ir)
			continue
		}
		var d *Device
		if create {
			d, err = s.Create(ctx, in)
		} else {
			in.UniqueID = Optional[string]{} // identifier is the match key
			d, err = s.Update(ctx, existing.ID, in)
		}
		if err != nil {
			ir.Status, ir.Message = "error", validationMessage(err)
			rep.Errors++
		} else if create {
			ir.Status, ir.DeviceID = "created", &d.ID
			rep.Created++
		} else {
			ir.Status, ir.DeviceID = "updated", &d.ID
			rep.Updated++
		}
		rep.Rows = append(rep.Rows, ir)
	}
	return rep, nil
}

func validationMessage(err error) string {
	e := httpx.AsError(err)
	if fe, ok := e.Details.([]httpx.FieldError); ok && len(fe) > 0 {
		parts := make([]string, len(fe))
		for i, f := range fe {
			parts[i] = f.Field + ": " + f.Message
		}
		return strings.Join(parts, "; ")
	}
	return e.Message
}

func (s *Service) findVisibleByUniqueID(ctx context.Context, uniqueID string) (*Device, error) {
	items, _, err := s.List(ctx, ListFilter{UniqueID: uniqueID, Page: httpx.Page{Limit: 1}})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	return items[0], nil
}

func rowInput(get func(string) (string, bool)) (DeviceInput, error) {
	var in DeviceInput
	setStr := func(o *Optional[string], col string) {
		if v, ok := get(col); ok {
			vv := v
			*o = Optional[string]{Set: true, Value: &vv}
		}
	}
	setStr(&in.UniqueID, "uniqueId")
	setStr(&in.Name, "name")
	setStr(&in.Phone, "phone")
	setStr(&in.Model, "model")
	setStr(&in.Contact, "contact")
	setStr(&in.Category, "category")
	if v, ok := get("groupId"); ok {
		in.GroupID.Set = true
		if v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return in, errors.New("groupId: invalid id")
			}
			in.GroupID.Value = &id
		}
	}
	if v, ok := get("disabled"); ok && v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return in, errors.New("disabled: must be true or false")
		}
		in.Disabled = Optional[bool]{Set: true, Value: &b}
	}
	if v, ok := get("expirationTime"); ok {
		in.ExpirationTime.Set = true
		if v != "" {
			t, err := httpx.ParseTime(v)
			if err != nil {
				return in, errors.New("expirationTime: must be ISO-8601")
			}
			in.ExpirationTime.Value = &t
		}
	}
	if v, ok := get("attributes"); ok && v != "" {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(v), &m); err != nil {
			return in, errors.New("attributes: must be a JSON object")
		}
		in.Attributes = Optional[map[string]any]{Set: true, Value: &m}
	}
	return in, nil
}

func (h handler) importDevices(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<20)
	rep, err := h.s.Import(r.Context(), r.Body, httpx.QueryBool(r, "dryRun"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, rep)
}

func (h handler) exportDevices(w http.ResponseWriter, r *http.Request) {
	items, _, err := h.s.List(r.Context(), ListFilter{Page: httpx.Page{Limit: 100000}})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="devices-`+time.Now().UTC().Format("20060102")+`.csv"`)
	cw := csv.NewWriter(w)
	_ = cw.Write(csvHeader)
	for _, d := range items {
		gid, exp := "", ""
		if d.GroupID != nil {
			gid = d.GroupID.String()
		}
		if d.ExpirationTime != nil {
			exp = d.ExpirationTime.Format(time.RFC3339)
		}
		attrs, _ := json.Marshal(d.Attributes)
		_ = cw.Write([]string{csvSafe(d.UniqueID), csvSafe(d.Name), gid, csvSafe(d.Phone), csvSafe(d.Model),
			csvSafe(d.Contact), d.Category, strconv.FormatBool(d.Disabled), exp, string(attrs)})
	}
	cw.Flush()
}

// csvSafe neutralises spreadsheet formula injection.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
