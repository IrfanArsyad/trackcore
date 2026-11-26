package compatibility

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql" // importer source dialect
	_ "github.com/jackc/pgx/v5/stdlib" // importer source dialect ("pgx")
)

// Source reads a pinned Traccar 6.17.0 database (tc_* tables, Liquibase
// schema) strictly read-only: every query is a SELECT and PostgreSQL
// sessions are opened with default_transaction_read_only=on.
type Source struct {
	db      *sql.DB
	dialect string
	loc     *time.Location // zone of the source "timestamp without time zone" values
}

// PinnedChangeset is the last Liquibase changeset of Traccar 6.17.0.
const PinnedChangeset = "changelog-6.17.0"

// OpenSource opens the source database.
func OpenSource(ctx context.Context, dialect, dsn string, loc *time.Location) (*Source, error) {
	if loc == nil {
		loc = time.UTC
	}
	var driver string
	switch dialect {
	case "postgres":
		driver = "pgx"
		if strings.Contains(dsn, "://") {
			u, err := url.Parse(dsn)
			if err != nil {
				return nil, fmt.Errorf("source DSN: %w", err)
			}
			qv := u.Query()
			qv.Set("default_transaction_read_only", "on")
			u.RawQuery = qv.Encode()
			dsn = u.String()
		} else {
			dsn += " default_transaction_read_only=on"
		}
	case "mysql":
		driver = "mysql"
		if !strings.Contains(dsn, "parseTime=") {
			sep := "?"
			if strings.Contains(dsn, "?") {
				sep = "&"
			}
			dsn += sep + "parseTime=true&loc=UTC"
		}
	default:
		return nil, fmt.Errorf("unsupported source dialect %q (postgres|mysql)", dialect)
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(pctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("source database: %w", err)
	}
	if dialect == "mysql" {
		if _, err := db.ExecContext(ctx, "SET SESSION TRANSACTION READ ONLY"); err != nil {
			db.Close()
			return nil, fmt.Errorf("source database: read-only session: %w", err)
		}
	}
	return &Source{db: db, dialect: dialect, loc: loc}, nil
}

// Close closes the source.
func (s *Source) Close() error { return s.db.Close() }

// RedactDSN removes credentials from a DSN for reports.
func RedactDSN(dsn string) string {
	if strings.Contains(dsn, "://") {
		if u, err := url.Parse(dsn); err == nil {
			if u.User != nil {
				u.User = url.User(u.User.Username())
			}
			qv := u.Query()
			for k := range qv {
				if strings.Contains(strings.ToLower(k), "pass") {
					qv.Set(k, "REDACTED")
				}
			}
			u.RawQuery = qv.Encode()
			return u.String()
		}
		return "REDACTED"
	}
	if strings.Contains(dsn, "=") && !strings.Contains(dsn, "@") { // key=value
		parts := strings.Fields(dsn)
		for i, p := range parts {
			if k, _, ok := strings.Cut(p, "="); ok && strings.Contains(strings.ToLower(k), "pass") {
				parts[i] = k + "=REDACTED"
			}
		}
		return strings.Join(parts, " ")
	}
	if i := strings.LastIndex(dsn, "@"); i >= 0 { // mysql user:pass@tcp(host)/db
		user, _, _ := strings.Cut(dsn[:i], ":")
		return user + ":REDACTED" + dsn[i:]
	}
	return "REDACTED"
}

func (s *Source) rebind(q string) string {
	if s.dialect != "postgres" {
		return q
	}
	var b strings.Builder
	n := 0
	for _, c := range q {
		if c == '?' {
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// SchemaVersion returns the last executed Liquibase changeset ids.
func (s *Source) SchemaVersion(ctx context.Context) (pinned bool, last string, unknown []string, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM databasechangelog ORDER BY orderexecuted`)
	if err != nil && s.dialect == "mysql" { // Liquibase creates upper-case bookkeeping tables on MySQL
		rows, err = s.db.QueryContext(ctx, `SELECT id FROM DATABASECHANGELOG ORDER BY orderexecuted`)
	}
	if err != nil {
		return false, "", nil, fmt.Errorf("source schema: databasechangelog: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return false, "", nil, err
		}
		last = id
		if id == PinnedChangeset {
			pinned = true
			unknown = nil
		} else if pinned {
			unknown = append(unknown, id) // changesets newer than 6.17.0
		}
	}
	return pinned, last, unknown, rows.Err()
}

// ---------------------------------------------------------------- scanning helpers

type flexBool struct{ V bool }

func (b *flexBool) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		b.V = false
	case bool:
		b.V = x
	case int64:
		b.V = x != 0
	case []byte:
		b.V = len(x) > 0 && (x[0] == 1 || x[0] == '1' || x[0] == 't' || x[0] == 'T')
	case string:
		b.V = x == "1" || strings.EqualFold(x, "true") || x == "t"
	default:
		return fmt.Errorf("flexBool: %T", v)
	}
	return nil
}

type flexTime struct {
	V   *time.Time
	loc *time.Location
}

func (t *flexTime) Scan(v any) error {
	var tm time.Time
	switch x := v.(type) {
	case nil:
		t.V = nil
		return nil
	case time.Time:
		tm = x
	case []byte:
		p, err := time.Parse("2006-01-02 15:04:05.999999", string(x))
		if err != nil {
			return err
		}
		tm = p
	case string:
		p, err := time.Parse("2006-01-02 15:04:05.999999", x)
		if err != nil {
			return err
		}
		tm = p
	default:
		return fmt.Errorf("flexTime: %T", v)
	}
	loc := t.loc
	if loc == nil {
		loc = time.UTC
	}
	w := time.Date(tm.Year(), tm.Month(), tm.Day(), tm.Hour(), tm.Minute(), tm.Second(), tm.Nanosecond(), loc).UTC()
	t.V = &w
	return nil
}

func (s *Source) ft() *flexTime { return &flexTime{loc: s.loc} }

// jsonAttrs parses an attributes column (JSON object text).
func jsonAttrs(s sql.NullString) (map[string]any, error) {
	out := map[string]any{}
	if !s.Valid || strings.TrimSpace(s.String) == "" {
		return out, nil
	}
	dec := json.NewDecoder(strings.NewReader(s.String))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return map[string]any{}, fmt.Errorf("attributes: %w", err)
	}
	return out, nil
}

// ---------------------------------------------------------------- rows

// SrcRow is a generic source row (column → value) plus parsed attributes.
type SrcRow struct {
	ID    int64
	Cols  map[string]any
	Attrs map[string]any
	Warn  string
}

func (r SrcRow) str(c string) string {
	switch v := r.Cols[c].(type) {
	case sql.NullString:
		return v.String
	case string:
		return v
	}
	return ""
}

func (r SrcRow) i64(c string) int64 {
	if v, ok := r.Cols[c].(sql.NullInt64); ok {
		return v.Int64
	}
	return 0
}

func (r SrcRow) f64(c string) float64 {
	if v, ok := r.Cols[c].(sql.NullFloat64); ok {
		return v.Float64
	}
	return 0
}

func (r SrcRow) boolean(c string) bool {
	if v, ok := r.Cols[c].(*flexBool); ok {
		return v.V
	}
	return false
}

func (r SrcRow) tm(c string) *time.Time {
	if v, ok := r.Cols[c].(*flexTime); ok {
		return v.V
	}
	return nil
}

func (r SrcRow) bytes(c string) []byte {
	if v, ok := r.Cols[c].(*[]byte); ok {
		return *v
	}
	return nil
}

// colType declares how a column is scanned.
type colType byte

const (
	cS colType = iota // string
	cI                // int64
	cF                // float64
	cB                // bool
	cT                // time
	cX                // bytes
)

// tableSpec lists the columns read from one tc_* table (6.17.0 schema).
type tableSpec struct {
	table string
	cols  []string
	types []colType
}

func spec(table string, cols ...any) tableSpec {
	t := tableSpec{table: table}
	for i := 0; i+1 < len(cols); i += 2 {
		t.cols = append(t.cols, cols[i].(string))
		t.types = append(t.types, cols[i+1].(colType))
	}
	return t
}

var srcTables = map[string]tableSpec{
	"user": spec("tc_users", "id", cI, "name", cS, "email", cS, "hashedpassword", cS, "salt", cS, "readonly", cB,
		"administrator", cB, "map", cS, "latitude", cF, "longitude", cF, "zoom", cI, "attributes", cS,
		"coordinateformat", cS, "disabled", cB, "expirationtime", cT, "devicelimit", cI, "userlimit", cI,
		"devicereadonly", cB, "phone", cS, "limitcommands", cB, "login", cS, "poilayer", cS, "disablereports", cB,
		"fixedemail", cB, "totpkey", cS, "temporary", cB),
	"group":    spec("tc_groups", "id", cI, "name", cS, "groupid", cI, "attributes", cS),
	"calendar": spec("tc_calendars", "id", cI, "name", cS, "data", cX, "attributes", cS),
	"device": spec("tc_devices", "id", cI, "name", cS, "uniqueid", cS, "lastupdate", cT, "positionid", cI, "groupid", cI,
		"attributes", cS, "phone", cS, "model", cS, "contact", cS, "category", cS, "disabled", cB, "expirationtime", cT,
		"calendarid", cI),
	"geofence":     spec("tc_geofences", "id", cI, "name", cS, "description", cS, "area", cS, "attributes", cS, "calendarid", cI),
	"attribute":    spec("tc_attributes", "id", cI, "description", cS, "type", cS, "attribute", cS, "expression", cS, "priority", cI),
	"driver":       spec("tc_drivers", "id", cI, "name", cS, "uniqueid", cS, "attributes", cS),
	"maintenance":  spec("tc_maintenances", "id", cI, "name", cS, "type", cS, "start", cF, "period", cF, "attributes", cS),
	"command":      spec("tc_commands", "id", cI, "description", cS, "type", cS, "textchannel", cB, "attributes", cS),
	"notification": spec("tc_notifications", "id", cI, "type", cS, "attributes", cS, "always", cB, "calendarid", cI, "notificators", cS, "commandid", cI, "description", cS),
	"order":        spec("tc_orders", "id", cI, "uniqueid", cS, "description", cS, "fromaddress", cS, "toaddress", cS, "attributes", cS),
	"server": spec("tc_servers", "id", cI, "registration", cB, "latitude", cF, "longitude", cF, "zoom", cI, "map", cS, "mapurl", cS,
		"readonly", cB, "attributes", cS, "forcesettings", cB, "coordinateformat", cS, "devicereadonly", cB, "limitcommands", cB,
		"poilayer", cS, "announcement", cS, "disablereports", cB, "overlayurl", cS),
	"position": spec("tc_positions", "id", cI, "protocol", cS, "deviceid", cI, "servertime", cT, "devicetime", cT, "fixtime", cT,
		"valid", cB, "latitude", cF, "longitude", cF, "altitude", cF, "speed", cF, "course", cF, "address", cS, "attributes", cS,
		"accuracy", cF, "network", cS, "geofenceids", cS),
	"event": spec("tc_events", "id", cI, "type", cS, "eventtime", cT, "deviceid", cI, "positionid", cI, "geofenceid", cI,
		"attributes", cS, "maintenanceid", cI),
}

// unsupportedTables are reported (counts) but not imported.
var unsupportedTables = map[string]string{
	"tc_reports":        "scheduled reports have a different model (recreate with /api/v1/reports/schedules)",
	"tc_commands_queue": "queued commands are not imported (avoid dual command dispatch during cutover)",
	"tc_device_device":  "device→device proximity links are not imported (use device attribute proximityDevices)",
	"tc_actions":        "upstream audit log is not imported (kept in the old database)",
	"tc_statistics":     "upstream statistics are not imported",
	"tc_revoked_tokens": "upstream tokens are not valid in TrackCore (credentials reissued)",
	"tc_keystore":       "upstream token signing keys are not imported",
	"tc_user_report":    "scheduled report links are not imported",
	"tc_device_report":  "scheduled report links are not imported",
	"tc_group_report":   "scheduled report links are not imported",
	"tc_protocols":      "protocol/port overrides: configure protocols.<name> (convert-config)",
}

// ReadAll reads one entity table entirely (configuration tables are small).
func (s *Source) ReadAll(ctx context.Context, entity string) ([]SrcRow, error) {
	return s.read(ctx, srcTables[entity], "", nil)
}

// ReadAfter reads up to limit rows with id > after (history tables).
func (s *Source) ReadAfter(ctx context.Context, entity string, after int64, limit int) ([]SrcRow, error) {
	return s.read(ctx, srcTables[entity], " WHERE id > ? ORDER BY id LIMIT "+strconv.Itoa(limit), []any{after})
}

func (s *Source) read(ctx context.Context, t tableSpec, where string, args []any) ([]SrcRow, error) {
	if t.table == "" {
		return nil, fmt.Errorf("unknown source entity")
	}
	q := "SELECT " + strings.Join(t.cols, ", ") + " FROM " + t.table + where
	if where == "" {
		q += " ORDER BY id"
	}
	rows, err := s.db.QueryContext(ctx, s.rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", t.table, err)
	}
	defer rows.Close()
	var out []SrcRow
	for rows.Next() {
		dest := make([]any, len(t.cols))
		for i, ty := range t.types {
			switch ty {
			case cS:
				dest[i] = &sql.NullString{}
			case cI:
				dest[i] = &sql.NullInt64{}
			case cF:
				dest[i] = &sql.NullFloat64{}
			case cB:
				dest[i] = &flexBool{}
			case cT:
				dest[i] = s.ft()
			case cX:
				b := []byte{}
				dest[i] = &b
			}
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("source %s: scan: %w", t.table, err)
		}
		row := SrcRow{Cols: map[string]any{}}
		for i, c := range t.cols {
			switch v := dest[i].(type) {
			case *sql.NullString:
				row.Cols[c] = *v
			case *sql.NullInt64:
				row.Cols[c] = *v
			case *sql.NullFloat64:
				row.Cols[c] = *v
			default:
				row.Cols[c] = v
			}
		}
		row.ID = row.i64("id")
		if _, has := row.Cols["attributes"]; has {
			a, err := jsonAttrs(row.Cols["attributes"].(sql.NullString))
			if err != nil {
				row.Warn = err.Error()
			}
			row.Attrs = a
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Count returns the row count of a table (0 when the table is missing).
func (s *Source) Count(ctx context.Context, table string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n)
	return n, err
}

// CountWhere counts rows of table with a condition on one column.
func (s *Source) countDevice(ctx context.Context, table string, device int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, s.rebind("SELECT count(*) FROM "+table+" WHERE deviceid = ?"), device).Scan(&n)
	return n, err
}

// LinkTables lists the tc_<owner>_<property> permission tables imported.
var LinkTables = []struct {
	Table, OwnerCol, PropCol string
	Owner, Prop              string // import entity names
}{
	{"tc_user_device", "userid", "deviceid", "user", "device"},
	{"tc_user_group", "userid", "groupid", "user", "group"},
	{"tc_user_geofence", "userid", "geofenceid", "user", "geofence"},
	{"tc_user_notification", "userid", "notificationid", "user", "notification"},
	{"tc_user_calendar", "userid", "calendarid", "user", "calendar"},
	{"tc_user_attribute", "userid", "attributeid", "user", "attribute"},
	{"tc_user_driver", "userid", "driverid", "user", "driver"},
	{"tc_user_command", "userid", "commandid", "user", "command"},
	{"tc_user_maintenance", "userid", "maintenanceid", "user", "maintenance"},
	{"tc_user_order", "userid", "orderid", "user", "order"},
	{"tc_user_user", "userid", "manageduserid", "user", "user"},
	{"tc_device_geofence", "deviceid", "geofenceid", "device", "geofence"},
	{"tc_device_notification", "deviceid", "notificationid", "device", "notification"},
	{"tc_device_attribute", "deviceid", "attributeid", "device", "attribute"},
	{"tc_device_driver", "deviceid", "driverid", "device", "driver"},
	{"tc_device_command", "deviceid", "commandid", "device", "command"},
	{"tc_device_maintenance", "deviceid", "maintenanceid", "device", "maintenance"},
	{"tc_device_order", "deviceid", "orderid", "device", "order"},
	{"tc_group_geofence", "groupid", "geofenceid", "group", "geofence"},
	{"tc_group_notification", "groupid", "notificationid", "group", "notification"},
	{"tc_group_attribute", "groupid", "attributeid", "group", "attribute"},
	{"tc_group_driver", "groupid", "driverid", "group", "driver"},
	{"tc_group_command", "groupid", "commandid", "group", "command"},
	{"tc_group_maintenance", "groupid", "maintenanceid", "group", "maintenance"},
	{"tc_group_order", "groupid", "orderid", "group", "order"},
}

// ReadLinks reads one link table.
func (s *Source) ReadLinks(ctx context.Context, table, ownerCol, propCol string) ([][2]int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+ownerCol+", "+propCol+" FROM "+table+" ORDER BY 1, 2")
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", table, err)
	}
	defer rows.Close()
	var out [][2]int64
	for rows.Next() {
		var a, b int64
		if err := rows.Scan(&a, &b); err != nil {
			return nil, err
		}
		out = append(out, [2]int64{a, b})
	}
	return out, rows.Err()
}
