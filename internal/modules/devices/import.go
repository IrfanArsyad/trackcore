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
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// CSV columns for bulk import/export.
var csvHeader = []string{"uniqueId", "name", "groupId", "phone", "model", "contact", "category", "disabled", "expirationTime", "attributes"}

// MaxImportRows bounds a single import.
const MaxImportRows = 10000

// Import upserts devices from CSV (header required). Rows are processed
// independently; dryRun validates without writing. Existing identifiers in
// the caller's visible set are updated (or reported "unchanged" when every
// column already matches); identifiers registered anywhere else — another
// user's device or another tenant — fail with a conflict that reveals
// nothing about the owner. groupId accepts a visible group's id (the export
// format) or its exact name (case-insensitive; ambiguous names fail).
// Values the export prefixed with ' (spreadsheet formula guard) are
// restored.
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
	groups := &groupResolver{s: s, ctx: ctx}
	for row := 2; ; row++ {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if row-1 > MaxImportRows {
			return nil, httpx.Invalid("file", fmt.Sprintf("at most %d rows per import", MaxImportRows))
		}
		ir := ImportRow{Row: row}
		fail := func(err error) {
			rowError(&ir, err)
			rep.Errors++
			rep.Rows = append(rep.Rows, ir)
		}
		if err != nil {
			fail(httpx.BadRequest(errMalformedRow))
			continue
		}
		get := func(col string) (string, bool) {
			i, ok := idx[col]
			if !ok || i >= len(rec) {
				return "", false
			}
			return strings.TrimSpace(rec[i]), true
		}
		in, perr := rowInput(get, groups.resolve)
		ir.UniqueID = str(in.UniqueID)
		if perr != nil {
			fail(perr)
			continue
		}
		existing, lerr := s.findVisibleByUniqueID(ctx, ir.UniqueID)
		if lerr != nil {
			fail(lerr)
			continue
		}
		create := existing == nil
		if verr := in.Validate(create); verr != nil {
			fail(verr)
			continue
		}
		if create {
			taken, terr := s.identifierTaken(ctx, ir.UniqueID)
			if terr != nil {
				return nil, terr
			}
			if taken {
				fail(httpx.Conflict(errIdentifierTaken))
				continue
			}
		} else if unchanged(existing, &in) {
			ir.Status, ir.DeviceID = "unchanged", &existing.ID
			rep.Unchanged++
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
			fail(err)
			continue
		}
		if create {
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

// errIdentifierTaken is the conflict message for identifiers registered
// outside the caller's visible devices (same text as the unique violation).
const errIdentifierTaken = "a device with this identifier is already registered"

const errMalformedRow = "malformed CSV row"

// rowError marks ir as failed with the API error's English message (field
// errors joined as "field: message; …"), its stable code and its field
// errors or details. Internal causes are never copied into the report.
func rowError(ir *ImportRow, err error) {
	e := httpx.AsError(err)
	ir.Status, ir.Code, ir.Message = "error", e.Code, validationMessage(err)
	if fe, ok := e.Details.([]httpx.FieldError); ok {
		ir.Fields = fe
	} else if e.Details != nil {
		ir.Details = e.Details
	}
}

// identifierTaken reports whether uniqueID is registered in any tenant. It
// is an existence check only (the same bit the global unique constraint
// reveals on insert); nothing about the owning device or tenant is read
// into the report.
func (s *Service) identifierTaken(ctx context.Context, uniqueID string) (bool, error) {
	var taken bool
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE unique_id=$1)`, uniqueID).Scan(&taken)
	})
	return taken, err
}

// unchanged reports whether applying in to d would leave every CSV column
// as it is (the identifier is the match key).
func unchanged(d *Device, in *DeviceInput) bool {
	after := *d
	applyDevice(&after, in)
	if after.Name != d.Name || after.Phone != d.Phone || after.Model != d.Model || after.Contact != d.Contact ||
		after.Category != d.Category || after.Disabled != d.Disabled || !sameTime(after.ExpirationTime, d.ExpirationTime) ||
		!sameUUID(after.GroupID, d.GroupID) {
		return false
	}
	a, _ := json.Marshal(after.Attributes)
	b, _ := json.Marshal(d.Attributes)
	return string(a) == string(b) || (len(after.Attributes) == 0 && len(d.Attributes) == 0)
}

func sameUUID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// groupResolver maps the groupId column (id or name) to a visible group,
// loading the caller's visible groups once per import.
type groupResolver struct {
	s      *Service
	ctx    context.Context
	loaded bool
	err    error
	ids    map[uuid.UUID]bool
	names  map[string][]uuid.UUID
}

func (g *groupResolver) resolve(v string) (*uuid.UUID, error) {
	if !g.loaded {
		g.loaded = true
		groups, err := g.s.ListGroups(g.ctx)
		g.err = err
		g.ids, g.names = map[uuid.UUID]bool{}, map[string][]uuid.UUID{}
		for _, gr := range groups {
			g.ids[gr.ID] = true
			k := strings.ToLower(strings.TrimSpace(gr.Name))
			g.names[k] = append(g.names[k], gr.ID)
		}
	}
	if g.err != nil {
		return nil, httpx.Invalid("groupId", "groups unavailable")
	}
	if id, err := uuid.Parse(v); err == nil {
		if !g.ids[id] {
			return nil, httpx.Invalid("groupId", "group not found")
		}
		return &id, nil
	}
	switch m := g.names[strings.ToLower(v)]; len(m) {
	case 0:
		return nil, httpx.Invalid("groupId", "group not found (use the group id or exact name)")
	case 1:
		id := m[0]
		return &id, nil
	default:
		return nil, httpx.Invalid("groupId", "several groups have this name, use the group id")
	}
}

// csvUnescape reverses csvSafe: a leading ' followed by a formula trigger
// character is the export guard, not data.
func csvUnescape(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune(csvGuardChars, rune(s[1])) {
		return s[1:]
	}
	return s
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

func rowInput(get func(string) (string, bool), group func(string) (*uuid.UUID, error)) (DeviceInput, error) {
	var in DeviceInput
	setStr := func(o *Optional[string], col string) {
		if v, ok := get(col); ok {
			vv := strings.TrimSpace(csvUnescape(v))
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
		if v = csvUnescape(v); v != "" {
			id, err := group(v)
			if err != nil {
				return in, err
			}
			in.GroupID.Value = id
		}
	}
	if v, ok := get("disabled"); ok && v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return in, httpx.Invalid("disabled", "must be true or false")
		}
		in.Disabled = Optional[bool]{Set: true, Value: &b}
	}
	if v, ok := get("expirationTime"); ok {
		in.ExpirationTime.Set = true
		if v != "" {
			t, err := httpx.ParseTime(v)
			if err != nil {
				return in, httpx.Invalid("expirationTime", "must be ISO-8601")
			}
			in.ExpirationTime.Value = &t
		}
	}
	if v, ok := get("attributes"); ok && v != "" {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(v), &m); err != nil {
			return in, httpx.Invalid("attributes", "must be a JSON object")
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

// csvGuardChars start a spreadsheet formula.
const csvGuardChars = "=+-@\t\r"

// csvSafe neutralises spreadsheet formula injection (reversed on import by
// csvUnescape).
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune(csvGuardChars, rune(s[0])) {
		return "'" + s
	}
	return s
}
