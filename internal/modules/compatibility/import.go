package compatibility

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
)

// TC-29-006/007/008 — offline Traccar database importer.
//
// The importer is an administrator CLI (`trackcore import-traccar …`), never a
// runtime path. It reads a pinned Traccar 6.17.0 database read-only, builds
// a mapping report (dry run = `plan`), creates every configuration object
// through the native API in-process (so validation, authorization, audit and
// permission links are the modules' own), preserves the original ids in
// legacy_id + import_id_map, imports positions/events history in
// checkpointed batches (ADR-013 direct writes), reconciles counts,
// references and unit conversions, and rolls back by import batch id.

// ImportDeps are the importer dependencies (wired by cmd/trackcore).
type ImportDeps struct {
	// DB is the TrackCore database opened with the OWNER (migration)
	// credentials: legacy-id preservation, sequence advancement and
	// history rows need them (ADR-013).
	DB *database.DB
	// Native serves the native /api/v1 routes and trusts the principal in
	// the request context (NativeFromRoutes / NativeFromRegistry): the
	// importer acts as a system principal of the target tenant.
	Native http.Handler
	// NativePrefix as in Deps.
	NativePrefix string
	// Devices is optional: global uniqueId conflict detection in plans and
	// lastUpdate/protocol restoration (DeviceDirectory.MarkUpdate).
	Devices contracts.DeviceDirectory
	// RetentionDays is tracking.retentionDays: positions older than the
	// window would be purged by the positions retention job, so they are
	// skipped and reported (0 = keep everything).
	RetentionDays int
	// Migrations is the embedded migration set (target schema check);
	// optional, defaults to skipping the "latest migration" comparison.
	Migrations fs.FS
	Log        *slog.Logger
	Now        func() time.Time
}

// ImportOptions control one importer invocation.
type ImportOptions struct {
	Command            string // plan|run|resume|reconcile|rollback|status
	Dialect            string
	DSN                string
	Tenant             string // UUID or name (created by run when missing)
	Batch              string
	Credentials        string // preserve|reissue
	LegacyIDs          string // preserve|remap
	History            bool
	BatchSize          int
	SourceTZ           string
	ServerAdmins       bool
	InvalidEmailDomain string
	AllowSchema        bool
	ReportPath         string
	Format             string
	SampleSize         int
}

// Issue is one per-object problem.
type Issue struct {
	Entity   string `json:"entity"`
	SourceID int64  `json:"sourceId"`
	Severity string `json:"severity"` // error|warning|info
	Message  string `json:"message"`
}

// EntityReport summarises one entity type.
type EntityReport struct {
	Source   int64 `json:"source"`
	Imported int64 `json:"imported"`
	Skipped  int64 `json:"skipped"`
	Remapped int64 `json:"remappedLegacyIds"`
}

// Check is one reconciliation result.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ImportReport is the mapping / run report.
type ImportReport struct {
	Command       string                   `json:"command"`
	DryRun        bool                     `json:"dryRun"`
	Batch         string                   `json:"batch,omitempty"`
	Tenant        string                   `json:"tenant,omitempty"`
	StartedAt     time.Time                `json:"startedAt"`
	FinishedAt    time.Time                `json:"finishedAt"`
	Source        map[string]any           `json:"source"`
	Target        map[string]any           `json:"target"`
	Options       map[string]any           `json:"options"`
	Entities      map[string]*EntityReport `json:"entities"`
	Links         map[string]*EntityReport `json:"links"`
	History       map[string]*EntityReport `json:"history"`
	Unsupported   []map[string]any         `json:"unsupported"`
	Credentials   map[string]any           `json:"credentials"`
	Issues        []Issue                  `json:"issues"`
	Reconcile     []Check                  `json:"reconciliation,omitempty"`
	Rollback      map[string]int64         `json:"rollback,omitempty"`
	FieldMappings []map[string]string      `json:"fieldMappings"`
}

func newReport(cmd string) *ImportReport {
	return &ImportReport{Command: cmd, StartedAt: time.Now().UTC(), Source: map[string]any{}, Target: map[string]any{},
		Options: map[string]any{}, Entities: map[string]*EntityReport{}, Links: map[string]*EntityReport{},
		History: map[string]*EntityReport{}, Credentials: map[string]any{}, FieldMappings: fieldMappings}
}

func (r *ImportReport) ent(name string) *EntityReport {
	if r.Entities[name] == nil {
		r.Entities[name] = &EntityReport{}
	}
	return r.Entities[name]
}

func (r *ImportReport) issue(entity string, id int64, sev, format string, args ...any) {
	if len(r.Issues) < 20000 {
		r.Issues = append(r.Issues, Issue{Entity: entity, SourceID: id, Severity: sev, Message: fmt.Sprintf(format, args...)})
	}
}

// fieldMappings documents conversions (part of every report).
var fieldMappings = []map[string]string{
	{"field": "position.speed", "source": "knots", "target": "m/s (÷1.94384, UnitsConverter ratio)"},
	{"field": "position.attributes.distance/totalDistance", "source": "attributes (m)", "target": "distance/total_distance columns (m)"},
	{"field": "position/event times", "source": "timestamp without time zone (--source-tz)", "target": "timestamptz UTC"},
	{"field": "device/group/geofence attributes.speedLimit", "source": "knots", "target": "m/s (geofence: speedLimit field)"},
	{"field": "geofence.area", "source": "WKT (lat lon)", "target": "area (validated, PostGIS geometry)"},
	{"field": "calendar.data", "source": "bytea iCalendar", "target": "text iCalendar (validated)"},
	{"field": "attribute.expression", "source": "JEXL", "target": "CEL via /api/v1/attributes/computed/convert-jexl (unsupported → skipped)"},
	{"field": "user.administrator", "source": "boolean", "target": "role admin (+serverAdmin with --server-admins)"},
	{"field": "user.userLimit != 0", "source": "manager", "target": "role manager"},
	{"field": "user.hashedpassword/salt", "source": "PBKDF2 (SHA1 | SHA256$iter)", "target": "preserved (identity verifies, rehashes to Argon2id on login) or reissued"},
	{"field": "user.map/latitude/longitude/zoom/poiLayer", "source": "columns", "target": "preferences.mapLayer / attributes traccar.*"},
	{"field": "notification.notificators", "source": "comma list", "target": "channels[]"},
	{"field": "ids", "source": "integer id", "target": "UUID + legacy_id (original id unless conflicting) + import_id_map"},
}

// ---------------------------------------------------------------- native handler helpers

// NativeFromRoutes builds the in-process native handler for the importer:
// mount registers module routes (relative /api/v1 paths) on a router that
// requires a principal already present in the request context.
func NativeFromRoutes(mount func(r chiRouter)) http.Handler { return nativeFromRoutes(mount) }

// ---------------------------------------------------------------- CLI

// ImportMain is the `trackcore import-traccar` entry point:
//
//	import plan     --source-dsn DSN [--dialect postgres|mysql] --tenant T [--report f] [--format md|json]
//	import run      --source-dsn DSN --tenant T [--credentials preserve|reissue] [--legacy-ids preserve|remap]
//	                [--history=true] [--batch-size 5000] [--source-tz UTC] [--server-admins] [--invalid-email-domain D]
//	import resume   --source-dsn DSN --tenant T --batch ID
//	import reconcile --source-dsn DSN --tenant T --batch ID
//	import rollback --tenant T --batch ID
//	import status   --tenant T [--batch ID]
func ImportMain(ctx context.Context, args []string, stdout io.Writer, deps ImportDeps) error {
	if len(args) == 0 {
		return errors.New("usage: import plan|run|resume|reconcile|rollback|status [flags]")
	}
	opt := ImportOptions{Command: args[0]}
	fs := flag.NewFlagSet("import "+args[0], flag.ContinueOnError)
	fs.SetOutput(stdout)
	fs.StringVar(&opt.Dialect, "dialect", "", "source dialect postgres|mysql (default from DSN)")
	fs.StringVar(&opt.DSN, "source-dsn", os.Getenv("TRACCAR_SOURCE_DSN"), "Traccar database DSN (or TRACCAR_SOURCE_DSN)")
	fs.StringVar(&opt.Tenant, "tenant", "", "target tenant UUID or name")
	fs.StringVar(&opt.Batch, "batch", "", "import batch id (resume/reconcile/rollback/status)")
	fs.StringVar(&opt.Credentials, "credentials", "preserve", "preserve upstream PBKDF2 hashes or reissue")
	fs.StringVar(&opt.LegacyIDs, "legacy-ids", "preserve", "preserve original ids as legacy_id or remap")
	fs.BoolVar(&opt.History, "history", true, "import positions and events")
	fs.IntVar(&opt.BatchSize, "batch-size", 5000, "history rows per checkpointed transaction")
	fs.StringVar(&opt.SourceTZ, "source-tz", "UTC", "time zone of the source timestamp columns (JVM zone of Traccar)")
	fs.BoolVar(&opt.ServerAdmins, "server-admins", false, "import Traccar administrators as TrackCore server administrators")
	fs.StringVar(&opt.InvalidEmailDomain, "invalid-email-domain", "", "rewrite non-email logins as <login>@<domain> instead of skipping")
	fs.BoolVar(&opt.AllowSchema, "allow-schema", false, "import even when the source schema is not exactly Traccar 6.17.0")
	fs.StringVar(&opt.ReportPath, "report", "", "write the report to this file (default stdout)")
	fs.StringVar(&opt.Format, "format", "md", "report format md|json")
	fs.IntVar(&opt.SampleSize, "sample", 200, "positions sampled for conversion validation")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	rep, err := RunImport(ctx, opt, deps)
	if rep != nil {
		if werr := writeImportReport(rep, opt, stdout); werr != nil && err == nil {
			err = werr
		}
	}
	return err
}

func writeImportReport(rep *ImportReport, opt ImportOptions, stdout io.Writer) error {
	var b []byte
	var err error
	if opt.Format == "json" {
		b, err = json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
	} else {
		b = []byte(rep.Markdown())
	}
	if opt.ReportPath != "" {
		return os.WriteFile(opt.ReportPath, b, 0o600)
	}
	_, err = stdout.Write(b)
	return err
}

// RunImport executes one importer command and returns its report.
func RunImport(ctx context.Context, opt ImportOptions, deps ImportDeps) (*ImportReport, error) {
	if deps.DB == nil {
		return nil, errors.New("import: target database not configured")
	}
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if opt.BatchSize <= 0 || opt.BatchSize > 50000 {
		opt.BatchSize = 5000
	}
	if opt.SampleSize <= 0 {
		opt.SampleSize = 200
	}
	switch opt.Credentials {
	case "preserve", "reissue":
	default:
		return nil, fmt.Errorf("import: --credentials must be preserve|reissue")
	}
	switch opt.LegacyIDs {
	case "preserve", "remap":
	default:
		return nil, fmt.Errorf("import: --legacy-ids must be preserve|remap")
	}
	if opt.Dialect == "" {
		opt.Dialect = "postgres"
		if strings.Contains(opt.DSN, "@tcp(") || strings.HasPrefix(opt.DSN, "mysql://") {
			opt.Dialect = "mysql"
		}
		opt.DSN = strings.TrimPrefix(opt.DSN, "mysql://")
	}
	loc, err := time.LoadLocation(opt.SourceTZ)
	if err != nil {
		return nil, fmt.Errorf("import: --source-tz: %w", err)
	}
	imp := &importer{deps: deps, opt: opt, rep: newReport(opt.Command), loc: loc,
		maps: map[string]map[int64]uuid.UUID{}, legacy: map[string]map[int64]int64{}}
	imp.m = New(Deps{DB: deps.DB, NativePrefix: deps.NativePrefix, Log: deps.Log, Now: deps.Now})
	imp.m.SetNative(deps.Native)
	imp.rep.Options = map[string]any{"credentials": opt.Credentials, "legacyIds": opt.LegacyIDs, "history": opt.History,
		"batchSize": opt.BatchSize, "sourceTz": opt.SourceTZ, "serverAdmins": opt.ServerAdmins,
		"invalidEmailDomain": opt.InvalidEmailDomain, "allowSchema": opt.AllowSchema}
	defer func() { imp.rep.FinishedAt = time.Now().UTC() }()
	switch opt.Command {
	case "plan":
		imp.rep.DryRun = true
		return imp.rep, imp.plan(ctx)
	case "run":
		return imp.rep, imp.run(ctx)
	case "resume":
		return imp.rep, imp.resume(ctx)
	case "reconcile":
		return imp.rep, imp.reconcileCmd(ctx)
	case "rollback":
		return imp.rep, imp.rollback(ctx)
	case "status":
		return imp.rep, imp.status(ctx)
	}
	return nil, fmt.Errorf("import: unknown command %q", opt.Command)
}

// ---------------------------------------------------------------- importer state

type importer struct {
	deps   ImportDeps
	opt    ImportOptions
	rep    *ImportReport
	m      *Module
	src    *Source
	loc    *time.Location
	tenant uuid.UUID
	batch  uuid.UUID
	p      *auth.Principal
	ids    *idCache
	ord    int64
	maps   map[string]map[int64]uuid.UUID // entity → source id → target UUID
	legacy map[string]map[int64]int64     // entity → source id → assigned legacy id
	rows   map[string][]SrcRow
}

// entityKinds maps import entity names to legacy kinds.
var entityKinds = map[string]Kind{"user": KindUser, "group": KindGroup, "device": KindDevice, "calendar": KindCalendar,
	"geofence": KindGeofence, "attribute": KindAttribute, "driver": KindDriver, "maintenance": KindMaintenance,
	"command": KindCommand, "notification": KindNotification, "order": KindOrder, "event": KindEvent}

// importOrder is the dependency order of configuration entities.
var importOrder = []string{"user", "group", "calendar", "device", "geofence", "attribute", "driver", "maintenance",
	"command", "notification", "order"}

func (imp *importer) ctx(ctx context.Context) context.Context {
	return withCredential(auth.WithPrincipal(ctx, imp.p), credential{})
}

func (imp *importer) principalFor(tenant uuid.UUID) *auth.Principal {
	p := auth.System(tenant)
	p.ServerAdmin = true
	p.Name = "traccar-import"
	return p
}

// native performs an in-process native call as the import principal.
func (imp *importer) native(ctx context.Context, method, path string, q map[string][]string, body, out any) (int, error) {
	return imp.m.jsonCall(imp.ctx(ctx), nil, method, path, q, body, out)
}

func (imp *importer) openSource(ctx context.Context) error {
	if imp.opt.DSN == "" {
		return errors.New("import: --source-dsn (or TRACCAR_SOURCE_DSN) is required")
	}
	src, err := OpenSource(ctx, imp.opt.Dialect, imp.opt.DSN, imp.loc)
	if err != nil {
		return err
	}
	imp.src = src
	pinned, last, unknown, err := src.SchemaVersion(ctx)
	if err != nil {
		return err
	}
	imp.rep.Source = map[string]any{"dialect": imp.opt.Dialect, "dsn": RedactDSN(imp.opt.DSN), "lastChangeset": last,
		"pinnedChangeset": PinnedChangeset, "pinned": pinned && len(unknown) == 0, "newerChangesets": unknown,
		"sourceTimezone": imp.loc.String()}
	if (!pinned || len(unknown) > 0) && !imp.opt.AllowSchema {
		return fmt.Errorf("import: source schema is not Traccar 6.17.0 (last changeset %q, newer %v); use --allow-schema to override", last, unknown)
	}
	return nil
}

// checkTarget verifies the target schema (migrations applied up to the
// compatibility range and, when known, the latest embedded migration).
func (imp *importer) checkTarget(ctx context.Context) error {
	var v int64
	err := imp.deps.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied`).Scan(&v)
	})
	if err != nil {
		return fmt.Errorf("import: target schema version (owner credentials required): %w", err)
	}
	imp.rep.Target["schemaVersion"] = v
	if v < 2500 {
		return fmt.Errorf("import: target schema version %d lacks the compatibility migrations (02500)", v)
	}
	if imp.deps.Migrations != nil {
		latest := latestMigrationIn(imp.deps.Migrations)
		imp.rep.Target["latestMigration"] = latest
		if latest > 0 && v != latest {
			return fmt.Errorf("import: target schema version %d differs from the binary's migrations (%d): run migrations first", v, latest)
		}
	}
	return nil
}

func latestMigrationIn(fsys fs.FS) int64 {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return 0
	}
	var max int64
	for _, e := range entries {
		num, _, _ := strings.Cut(e.Name(), "_")
		if n, err := strconv.ParseInt(num, 10, 64); err == nil && strings.HasSuffix(e.Name(), ".sql") && n > max {
			max = n
		}
	}
	return max
}

// resolveTenant finds (or, for run, creates) the target tenant.
func (imp *importer) resolveTenant(ctx context.Context, create bool) error {
	ref := strings.TrimSpace(imp.opt.Tenant)
	if ref == "" {
		return errors.New("import: --tenant is required")
	}
	sa := &auth.Principal{Role: auth.RoleAdmin, ServerAdmin: true, Method: auth.MethodSystem, Name: "traccar-import", DeviceLimit: -1, UserLimit: -1}
	sctx := withCredential(auth.WithPrincipal(ctx, sa), credential{})
	if id, err := uuid.Parse(ref); err == nil {
		var t obj
		if _, err := imp.m.jsonCall(sctx, nil, http.MethodGet, "/tenants/"+id.String(), nil, nil, &t); err != nil {
			return fmt.Errorf("import: tenant %s: %w", id, err)
		}
		imp.tenant = id
	} else {
		items, err := imp.m.listAll(sctx, nil, "/tenants", nil)
		if err != nil {
			return fmt.Errorf("import: list tenants: %w", err)
		}
		for _, t := range items {
			if strings.EqualFold(strOf(t["name"]), ref) {
				imp.tenant = uuidOf(t["id"])
			}
		}
		if imp.tenant == uuid.Nil {
			if !create {
				imp.rep.Target["tenantCreated"] = false
				imp.rep.Target["tenant"] = ref + " (will be created)"
				imp.p = imp.principalFor(uuid.Nil)
				return nil
			}
			var t obj
			if _, err := imp.m.jsonCall(sctx, nil, http.MethodPost, "/tenants", nil, obj{"name": ref}, &t); err != nil {
				return fmt.Errorf("import: create tenant %q: %w", ref, err)
			}
			imp.tenant = uuidOf(t["id"])
			imp.rep.Target["tenantCreated"] = true
		}
	}
	imp.rep.Tenant = imp.tenant.String()
	imp.p = imp.principalFor(imp.tenant)
	imp.ids = newIDCache(imp.m.ids, imp.tenant)
	return nil
}

func (imp *importer) readSource(ctx context.Context) error {
	imp.rows = map[string][]SrcRow{}
	for _, e := range append(append([]string{}, importOrder...), "server") {
		rows, err := imp.src.ReadAll(ctx, e)
		if err != nil {
			return err
		}
		imp.rows[e] = rows
		if e != "server" {
			imp.rep.ent(e).Source = int64(len(rows))
		}
		for _, r := range rows {
			if r.Warn != "" {
				imp.rep.issue(e, r.ID, "warning", "%s (attributes reset to {})", r.Warn)
			}
		}
	}
	for _, t := range sortedKeys(unsupportedTables) {
		n, err := imp.src.Count(ctx, t)
		if err != nil {
			continue
		}
		if n > 0 {
			imp.rep.Unsupported = append(imp.rep.Unsupported, map[string]any{"table": t, "rows": n, "reason": unsupportedTables[t]})
		}
	}
	for _, h := range []struct{ name, table string }{{"positions", "tc_positions"}, {"events", "tc_events"}} {
		n, err := imp.src.Count(ctx, h.table)
		if err != nil {
			return err
		}
		imp.rep.History[h.name] = &EntityReport{Source: n}
	}
	for _, lt := range LinkTables {
		n, err := imp.src.Count(ctx, lt.Table)
		if err != nil {
			return err
		}
		imp.rep.Links[lt.Table] = &EntityReport{Source: n}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------- plan (dry run)

func (imp *importer) plan(ctx context.Context) error {
	if err := imp.openSource(ctx); err != nil {
		return err
	}
	defer imp.src.Close()
	if err := imp.checkTarget(ctx); err != nil {
		return err
	}
	if err := imp.resolveTenant(ctx, false); err != nil {
		return err
	}
	if err := imp.readSource(ctx); err != nil {
		return err
	}
	// users: email validity, credential format
	for _, r := range imp.rows["user"] {
		if _, ok := imp.email(r); !ok {
			imp.rep.issue("user", r.ID, "error", "login %q is not a valid e-mail address (skipped unless --invalid-email-domain)", r.str("email"))
		}
		imp.credentialPlan(r)
	}
	// devices: global uniqueId conflicts
	if imp.deps.Devices != nil {
		for _, r := range imp.rows["device"] {
			if ref, err := imp.deps.Devices.ResolveUniqueID(ctx, r.str("uniqueid")); err == nil {
				imp.rep.issue("device", r.ID, "error", "uniqueId %q already registered in tenant %s", r.str("uniqueid"), ref.TenantID)
			}
		}
	}
	// computed attributes: JEXL conversion diagnostics
	for _, r := range imp.rows["attribute"] {
		if _, err := imp.convertJEXL(ctx, r); err != nil {
			imp.rep.issue("attribute", r.ID, "error", "%v", err)
		}
	}
	// legacy id conflicts
	if imp.opt.LegacyIDs == "preserve" {
		for _, e := range importOrder {
			ids := make([]int64, 0, len(imp.rows[e]))
			for _, r := range imp.rows[e] {
				ids = append(ids, r.ID)
			}
			taken, err := imp.takenLegacy(ctx, entityKinds[e], ids)
			if err != nil {
				return err
			}
			for _, id := range taken {
				imp.rep.issue(e, id, "warning", "legacy id %d already used; a new id will be assigned (import_id_map keeps the original)", id)
			}
		}
	}
	for _, r := range imp.rows["calendar"] {
		if len(r.bytes("data")) == 0 {
			imp.rep.issue("calendar", r.ID, "error", "empty calendar data")
		}
	}
	return nil
}

func (imp *importer) takenLegacy(ctx context.Context, k Kind, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	t, err := table(k)
	if err != nil {
		return nil, err
	}
	var out []int64
	err = imp.deps.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT legacy_id FROM `+t+` WHERE legacy_id = ANY($1) ORDER BY 1`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
		}
		return rows.Err()
	})
	return out, err
}

func (imp *importer) email(r SrcRow) (string, bool) {
	e := strings.ToLower(strings.TrimSpace(r.str("email")))
	if validImportEmail(e) {
		return e, true
	}
	if imp.opt.InvalidEmailDomain != "" {
		local := strings.Map(func(c rune) rune {
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_' {
				return c
			}
			return '-'
		}, e)
		if local == "" {
			local = "user" + strconv.FormatInt(r.ID, 10)
		}
		return local + "@" + imp.opt.InvalidEmailDomain, true
	}
	return e, false
}

func validImportEmail(s string) bool {
	at := strings.LastIndex(s, "@")
	return at > 0 && at < len(s)-3 && strings.Contains(s[at+1:], ".") && !strings.ContainsAny(s, " \t<>\"") && len(s) <= 254
}

// legacyHashFormat reports whether identity can verify the stored hash.
func legacyHashFormat(hash, salt string) bool {
	if hash == "" || salt == "" {
		return false
	}
	if _, err := hex.DecodeString(salt); err != nil {
		return false
	}
	parts := strings.Split(hash, "$")
	switch len(parts) {
	case 1:
		_, err := hex.DecodeString(hash)
		return err == nil
	case 3:
		_, err := strconv.Atoi(parts[1])
		_, err2 := hex.DecodeString(parts[2])
		return parts[0] == "PBKDF2WithHmacSHA256" && err == nil && err2 == nil
	}
	return false
}

func (imp *importer) credentialPlan(r SrcRow) string {
	if imp.opt.Credentials == "preserve" && legacyHashFormat(r.str("hashedpassword"), r.str("salt")) {
		imp.rep.Credentials["preserved"] = int64Of(imp.rep.Credentials["preserved"]) + 1
		return "preserve"
	}
	imp.rep.Credentials["reissued"] = int64Of(imp.rep.Credentials["reissued"]) + 1
	if r.str("totpkey") != "" {
		imp.rep.Credentials["totpReenrolment"] = int64Of(imp.rep.Credentials["totpReenrolment"]) + 1
	}
	return "reissue"
}

// convertJEXL converts a computed attribute row and reports every converter
// message, so changed semantics can be reviewed in the plan and run reports.
func (imp *importer) convertJEXL(ctx context.Context, row SrcRow) (string, error) {
	r, _ := http.NewRequestWithContext(imp.ctx(ctx), http.MethodPost, "/", nil)
	cel, diags, err := imp.m.convertJEXL(r, row.str("expression"), row.str("attribute"))
	for _, d := range diags {
		imp.rep.issue("attribute", row.ID, d.Severity, "%s", d.Message)
	}
	return cel, err
}

// ---------------------------------------------------------------- batches

func (imp *importer) createBatch(ctx context.Context) error {
	imp.batch = uuid.New()
	imp.rep.Batch = imp.batch.String()
	opts, _ := json.Marshal(imp.rep.Options)
	return imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO import_batches (tenant_id, id, source_dialect, source_ref, source_schema, target_schema, status, options)
			VALUES ($1,$2,$3,$4,$5,$6,'running',$7)`, imp.tenant, imp.batch, imp.opt.Dialect, RedactDSN(imp.opt.DSN),
			strOf(imp.rep.Source["lastChangeset"]), int64Of(imp.rep.Target["schemaVersion"]), opts)
		return err
	})
}

func (imp *importer) setStatus(ctx context.Context, status string, failure error) {
	rep, _ := json.Marshal(imp.rep)
	var msg *string
	if failure != nil {
		s := failure.Error()
		msg = &s
	}
	err := imp.deps.DB.Tx(context.WithoutCancel(ctx), database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE import_batches SET status=$3, report=$4, error=$5, updated_at=now(),
			finished_at = CASE WHEN $3 IN ('completed','failed','rolled_back') THEN now() ELSE finished_at END
			WHERE tenant_id=$1 AND id=$2`, imp.tenant, imp.batch, status, rep, msg)
		return err
	})
	if err != nil {
		imp.deps.Log.Warn("import: update batch status", "err", err)
	}
}

func (imp *importer) loadBatch(ctx context.Context) error {
	id, err := uuid.Parse(imp.opt.Batch)
	if err != nil {
		return errors.New("import: --batch must be a batch UUID")
	}
	imp.batch = id
	imp.rep.Batch = id.String()
	var status string
	var opts []byte
	var created bool
	err = imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT status, options, coalesce((report->'target'->>'tenantCreated')::boolean, false)
			FROM import_batches WHERE tenant_id=$1 AND id=$2`, imp.tenant, id).Scan(&status, &opts, &created)
	})
	if database.IsNoRows(err) {
		return fmt.Errorf("import: batch %s not found in tenant %s", id, imp.tenant)
	}
	if err != nil {
		return err
	}
	imp.rep.Target["batchStatus"] = status
	imp.rep.Target["tenantCreated"] = created
	var o map[string]any
	if json.Unmarshal(opts, &o) == nil {
		if v, ok := o["legacyIds"].(string); ok {
			imp.opt.LegacyIDs = v
		}
	}
	return imp.loadMaps(ctx)
}

// loadMaps restores the id maps of a batch.
func (imp *importer) loadMaps(ctx context.Context) error {
	return imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT entity, source_id, target_id, coalesce(legacy_id,0), ordinal FROM import_id_map
			WHERE tenant_id=$1 AND batch_id=$2 AND entity NOT IN ('position','link')`, imp.tenant, imp.batch)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e string
			var src, leg, ord int64
			var tgt *uuid.UUID
			if err := rows.Scan(&e, &src, &tgt, &leg, &ord); err != nil {
				return err
			}
			if tgt != nil {
				imp.remember(e, src, *tgt, leg)
			}
			if ord > imp.ord {
				imp.ord = ord
			}
		}
		return rows.Err()
	})
}

func (imp *importer) remember(entity string, src int64, id uuid.UUID, legacy int64) {
	if imp.maps[entity] == nil {
		imp.maps[entity] = map[int64]uuid.UUID{}
		imp.legacy[entity] = map[int64]int64{}
	}
	imp.maps[entity][src] = id
	imp.legacy[entity][src] = legacy
	if k, ok := entityKinds[entity]; ok && imp.ids != nil {
		imp.ids.put(k, legacy, id)
	}
}

// recordMap writes one import_id_map row.
func (imp *importer) recordMap(ctx context.Context, entity string, src int64, id *uuid.UUID, num *int64, legacy int64) error {
	imp.ord++
	return imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO import_id_map (tenant_id, batch_id, entity, source_id, target_id, target_num, legacy_id, ordinal)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (tenant_id, batch_id, entity, source_id) DO NOTHING`,
			imp.tenant, imp.batch, entity, src, id, num, nullIfZero(legacy), imp.ord)
		return err
	})
}

func nullIfZero(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// assignLegacy writes the original id into legacy_id (ADR-012/013) when
// requested and free; returns the legacy id finally assigned.
func (imp *importer) assignLegacy(ctx context.Context, k Kind, id uuid.UUID, orig int64) (int64, bool, error) {
	t, err := table(k)
	if err != nil {
		return 0, false, err
	}
	remapped := false
	if imp.opt.LegacyIDs == "preserve" {
		err := imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE `+t+` SET legacy_id=$3 WHERE tenant_id=$1 AND id=$2`, imp.tenant, id, orig)
			return err
		})
		if database.IsUniqueViolation(err) {
			remapped = true
		} else if err != nil {
			return 0, false, err
		}
	} else {
		remapped = true
	}
	var leg int64
	err = imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT legacy_id FROM `+t+` WHERE tenant_id=$1 AND id=$2`, imp.tenant, id).Scan(&leg)
	})
	return leg, remapped && leg != orig, err
}

// reserveLegacyIDs moves each identity sequence beyond the largest source
// id before objects are created, so ids generated during the import never
// collide with original ids still to be assigned (only pre-existing target
// rows can cause remapping).
func (imp *importer) reserveLegacyIDs(ctx context.Context) error {
	if imp.opt.LegacyIDs != "preserve" {
		return nil
	}
	return imp.deps.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		for _, e := range importOrder {
			var max int64
			for _, r := range imp.rows[e] {
				if r.ID > max {
					max = r.ID
				}
			}
			t := LegacyTables[entityKinds[e]]
			if _, err := tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence('`+t+`','legacy_id'),
				GREATEST((SELECT coalesce(max(legacy_id),0) FROM `+t+`), $1, 1))`, max); err != nil {
				return fmt.Errorf("reserve %s legacy ids: %w", t, err)
			}
		}
		return nil
	})
}

// advanceSequences moves every identity sequence beyond the imported maximum.
func (imp *importer) advanceSequences(ctx context.Context) error {
	tables := make([]string, 0, len(LegacyTables))
	for _, t := range LegacyTables {
		tables = append(tables, t)
	}
	sort.Strings(tables)
	return imp.deps.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		for _, t := range tables {
			if _, err := tx.Exec(ctx, `SELECT setval(pg_get_serial_sequence('`+t+`','legacy_id'),
				GREATEST((SELECT coalesce(max(legacy_id),0) FROM `+t+`), 1))`); err != nil {
				return fmt.Errorf("advance %s legacy_id sequence: %w", t, err)
			}
		}
		_, err := tx.Exec(ctx, `SELECT setval('positions_id_seq', GREATEST((SELECT coalesce(max(id),0) FROM positions), 1))`)
		return err
	})
}

// ---------------------------------------------------------------- run

func (imp *importer) run(ctx context.Context) (err error) {
	if err := imp.openSource(ctx); err != nil {
		return err
	}
	defer imp.src.Close()
	if err := imp.checkTarget(ctx); err != nil {
		return err
	}
	if err := imp.resolveTenant(ctx, true); err != nil {
		return err
	}
	if err := imp.readSource(ctx); err != nil {
		return err
	}
	if err := imp.createBatch(ctx); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			imp.setStatus(ctx, "failed", err)
		}
	}()
	if err := imp.reserveLegacyIDs(ctx); err != nil {
		return err
	}
	if err := imp.importEntities(ctx); err != nil {
		return err
	}
	if err := imp.importLinks(ctx); err != nil {
		return err
	}
	imp.importServer(ctx)
	if err := imp.advanceSequences(ctx); err != nil {
		return err
	}
	imp.setStatus(ctx, "entities_done", nil)
	if imp.opt.History {
		imp.setStatus(ctx, "history_running", nil)
		if err := imp.importHistory(ctx); err != nil {
			return err
		}
		if err := imp.advanceSequences(ctx); err != nil {
			return err
		}
	}
	if err := imp.reconcile(ctx); err != nil {
		return err
	}
	imp.setStatus(ctx, "completed", nil)
	return nil
}

func (imp *importer) resume(ctx context.Context) (err error) {
	if err := imp.openSource(ctx); err != nil {
		return err
	}
	defer imp.src.Close()
	if err := imp.checkTarget(ctx); err != nil {
		return err
	}
	if err := imp.resolveTenant(ctx, false); err != nil {
		return err
	}
	if imp.tenant == uuid.Nil {
		return errors.New("import: tenant not found")
	}
	if err := imp.loadBatch(ctx); err != nil {
		return err
	}
	if err := imp.readSource(ctx); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			imp.setStatus(ctx, "failed", err)
		}
	}()
	imp.setStatus(ctx, "history_running", nil)
	if err := imp.importHistory(ctx); err != nil {
		return err
	}
	if err := imp.advanceSequences(ctx); err != nil {
		return err
	}
	if err := imp.reconcile(ctx); err != nil {
		return err
	}
	imp.setStatus(ctx, "completed", nil)
	return nil
}

func (imp *importer) reconcileCmd(ctx context.Context) error {
	if err := imp.openSource(ctx); err != nil {
		return err
	}
	defer imp.src.Close()
	if err := imp.resolveTenant(ctx, false); err != nil {
		return err
	}
	if imp.tenant == uuid.Nil {
		return errors.New("import: tenant not found")
	}
	if err := imp.loadBatch(ctx); err != nil {
		return err
	}
	if err := imp.readSource(ctx); err != nil {
		return err
	}
	return imp.reconcile(ctx)
}

func (imp *importer) status(ctx context.Context) error {
	if err := imp.resolveTenant(ctx, false); err != nil {
		return err
	}
	if imp.tenant == uuid.Nil {
		return errors.New("import: tenant not found")
	}
	return imp.deps.DB.ReadTx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, status, started_at, finished_at, coalesce(error,'') FROM import_batches
			WHERE tenant_id=$1 AND ($2 = '' OR id::text = $2) ORDER BY started_at DESC`, imp.tenant, imp.opt.Batch)
		if err != nil {
			return err
		}
		defer rows.Close()
		var list []map[string]any
		for rows.Next() {
			var id uuid.UUID
			var st, e string
			var started time.Time
			var fin *time.Time
			if err := rows.Scan(&id, &st, &started, &fin, &e); err != nil {
				return err
			}
			list = append(list, map[string]any{"batch": id, "status": st, "startedAt": started, "finishedAt": fin, "error": e})
		}
		imp.rep.Target["batches"] = list
		return rows.Err()
	})
}

// ---------------------------------------------------------------- entities

// upstreamObject builds the upstream JSON shape of a source row (the same
// shape the REST adapter receives), with references rewritten to the
// legacy ids assigned in this batch.
func (imp *importer) upstreamObject(entity string, r SrcRow) obj {
	ref := func(e string, col string) int64 {
		if id := r.i64(col); id > 0 {
			return imp.legacy[e][id]
		}
		return 0
	}
	attrs := r.Attrs
	if attrs == nil {
		attrs = map[string]any{}
	}
	tm := func(c string) any {
		if t := r.tm(c); t != nil {
			return FormatTime(*t)
		}
		return nil
	}
	switch entity {
	case "user":
		u := obj{"name": r.str("name"), "phone": r.str("phone"), "readonly": r.boolean("readonly"),
			"administrator": r.boolean("administrator"), "map": r.str("map"), "latitude": r.f64("latitude"),
			"longitude": r.f64("longitude"), "zoom": r.i64("zoom"), "coordinateFormat": r.str("coordinateformat"),
			"disabled": r.boolean("disabled"), "expirationTime": tm("expirationtime"), "deviceLimit": r.i64("devicelimit"),
			"userLimit": r.i64("userlimit"), "deviceReadonly": r.boolean("devicereadonly"), "limitCommands": r.boolean("limitcommands"),
			"poiLayer": r.str("poilayer"), "disableReports": r.boolean("disablereports"), "fixedEmail": r.boolean("fixedemail"),
			"login": r.str("login"), "attributes": attrs}
		if strings.TrimSpace(r.str("name")) == "" {
			u["name"] = r.str("email")
		}
		return u
	case "group":
		return obj{"name": r.str("name"), "groupId": ref("group", "groupid"), "attributes": attrs}
	case "calendar":
		return obj{"name": r.str("name"), "data": base64.StdEncoding.EncodeToString(r.bytes("data")), "attributes": attrs}
	case "device":
		return obj{"name": r.str("name"), "uniqueId": r.str("uniqueid"), "groupId": ref("group", "groupid"),
			"calendarId": ref("calendar", "calendarid"), "phone": r.str("phone"), "model": r.str("model"),
			"contact": r.str("contact"), "category": r.str("category"), "disabled": r.boolean("disabled"),
			"expirationTime": tm("expirationtime"), "attributes": attrs}
	case "geofence":
		return obj{"name": r.str("name"), "description": r.str("description"), "area": r.str("area"),
			"calendarId": ref("calendar", "calendarid"), "attributes": attrs}
	case "attribute":
		return obj{"description": r.str("description"), "attribute": r.str("attribute"), "expression": r.str("expression"),
			"type": r.str("type"), "priority": r.i64("priority")}
	case "driver":
		return obj{"name": r.str("name"), "uniqueId": r.str("uniqueid"), "attributes": attrs}
	case "maintenance":
		return obj{"name": r.str("name"), "type": r.str("type"), "start": r.f64("start"), "period": r.f64("period"), "attributes": attrs}
	case "command":
		return obj{"description": r.str("description"), "type": r.str("type"), "textChannel": r.boolean("textchannel"), "attributes": attrs}
	case "notification":
		return obj{"type": r.str("type"), "always": r.boolean("always"), "calendarId": ref("calendar", "calendarid"),
			"commandId": ref("command", "commandid"), "notificators": r.str("notificators"), "description": r.str("description"),
			"attributes": attrs}
	case "order":
		return obj{"uniqueId": r.str("uniqueid"), "description": r.str("description"), "fromAddress": r.str("fromaddress"),
			"toAddress": r.str("toaddress"), "attributes": attrs}
	}
	return obj{}
}

var entityByName = map[string]*entity{"user": userEntity, "group": groupEntity, "calendar": calendarEntity, "device": deviceEntity,
	"geofence": geofenceEntity, "attribute": attributeEntity, "driver": driverEntity, "maintenance": maintenanceEntity,
	"command": commandEntity, "notification": notificationEntity, "order": orderEntity}

func (imp *importer) importEntities(ctx context.Context) error {
	x := &xf{ctx: imp.ctx(ctx), ids: imp.ids}
	for _, name := range importOrder {
		rows := imp.rows[name]
		if name == "group" {
			rows = parentsFirst(rows)
		}
		for _, r := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := imp.importOne(ctx, x, name, r); err != nil {
				return err
			}
		}
	}
	return nil
}

// parentsFirst orders groups so parents are created before children.
func parentsFirst(rows []SrcRow) []SrcRow {
	byID := map[int64]SrcRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	done := map[int64]bool{}
	var out []SrcRow
	var visit func(r SrcRow, depth int)
	visit = func(r SrcRow, depth int) {
		if done[r.ID] || depth > 64 {
			return
		}
		if p, ok := byID[r.i64("groupid")]; ok && p.ID != r.ID {
			visit(p, depth+1)
		}
		if !done[r.ID] {
			done[r.ID] = true
			out = append(out, r)
		}
	}
	for _, r := range rows {
		visit(r, 0)
	}
	return out
}

// importOne creates one object natively; per-object failures are reported
// (and skipped), infrastructure failures abort the batch.
func (imp *importer) importOne(ctx context.Context, x *xf, name string, r SrcRow) error {
	e := entityByName[name]
	ent := imp.rep.ent(name)
	u := imp.upstreamObject(name, r)
	body, err := e.toNative(x, u, nil)
	if err != nil {
		ent.Skipped++
		imp.rep.issue(name, r.ID, "error", "mapping: %v", err)
		return nil
	}
	mode := ""
	switch name {
	case "user":
		email, ok := imp.email(r)
		if !ok {
			ent.Skipped++
			imp.rep.issue(name, r.ID, "error", "login %q is not a valid e-mail address", r.str("email"))
			return nil
		}
		body["email"] = email
		if imp.opt.ServerAdmins && r.boolean("administrator") {
			body["serverAdmin"] = true
		}
		mode = imp.credentialPlan(r)
	case "attribute":
		cel, err := imp.convertJEXL(ctx, r)
		if err != nil {
			ent.Skipped++
			imp.rep.issue(name, r.ID, "error", "%v (original: %s)", err, r.str("expression"))
			return nil
		}
		body["expression"] = cel
		if cel != r.str("expression") {
			imp.rep.issue(name, r.ID, "info", "JEXL %q converted to CEL %q", r.str("expression"), cel)
		}
	}
	var created obj
	_, err = imp.native(ctx, http.MethodPost, e.native, nil, body, &created)
	if err != nil && name == "device" && body["category"] != nil && isFieldError(err, "category") {
		imp.rep.issue(name, r.ID, "warning", "category %q not supported; imported without category", body["category"])
		delete(body, "category")
		_, err = imp.native(ctx, http.MethodPost, e.native, nil, body, &created)
	}
	if err != nil {
		var ne *nativeError
		if errors.As(err, &ne) && ne.Status < 500 {
			ent.Skipped++
			imp.rep.issue(name, r.ID, "error", "rejected by TrackCore: %s", validationMessage(ne.Message, ne.Details))
			return nil
		}
		return fmt.Errorf("import %s %d: %w", name, r.ID, err)
	}
	id := uuidOf(created["id"])
	if id == uuid.Nil {
		return fmt.Errorf("import %s %d: native response without id", name, r.ID)
	}
	leg, remapped, err := imp.assignLegacy(ctx, entityKinds[name], id, r.ID)
	if err != nil {
		return err
	}
	if remapped {
		ent.Remapped++
		imp.rep.issue(name, r.ID, "warning", "original id %d in use; legacy id %d assigned", r.ID, leg)
	}
	imp.remember(name, r.ID, id, leg)
	if err := imp.recordMap(ctx, name, r.ID, &id, nil, leg); err != nil {
		return err
	}
	ent.Imported++
	if name == "user" {
		if err := imp.applyCredentials(ctx, id, r, mode); err != nil {
			return err
		}
	}
	if name == "device" && imp.deps.Devices != nil {
		if t := r.tm("lastupdate"); t != nil {
			_ = imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
				return imp.deps.Devices.MarkUpdate(ctx, tx, imp.tenant, id, "", *t)
			})
		}
	}
	return nil
}

func isFieldError(err error, field string) bool {
	var ne *nativeError
	return errors.As(err, &ne) && strings.Contains(string(ne.Details), `"`+field+`"`)
}

// applyCredentials preserves the upstream PBKDF2 hash (identity verifies it
// and rehashes to Argon2id at the next login) or leaves the account without
// password (reissue: the user resets it). TOTP secrets are never imported.
func (imp *importer) applyCredentials(ctx context.Context, id uuid.UUID, r SrcRow, mode string) error {
	if mode != "preserve" {
		imp.rep.issue("user", r.ID, "info", "credentials reissued: %s must use password reset", r.str("email"))
		return nil
	}
	return imp.deps.DB.Tx(ctx, database.Tenant(imp.tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE users SET password_hash=$3, password_salt=$4, password_changed_at=now()
			WHERE tenant_id=$1 AND id=$2`, imp.tenant, id, r.str("hashedpassword"), r.str("salt"))
		return err
	})
}

// ---------------------------------------------------------------- links

func (imp *importer) importLinks(ctx context.Context) error {
	for _, lt := range LinkTables {
		lr := imp.rep.Links[lt.Table]
		if lr == nil {
			lr = &EntityReport{}
			imp.rep.Links[lt.Table] = lr
		}
		pairs, err := imp.src.ReadLinks(ctx, lt.Table, lt.OwnerCol, lt.PropCol)
		if err != nil {
			return err
		}
		lr.Source = int64(len(pairs))
		if lt.Owner == "device" && lt.Prop == "order" {
			imp.deviceOrders(ctx, pairs, lr)
			continue
		}
		var batch []obj
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			_, err := imp.native(ctx, http.MethodPost, "/permissions/bulk", nil, batch, nil)
			if err == nil {
				lr.Imported += int64(len(batch))
				batch = batch[:0]
				return nil
			}
			var ne *nativeError
			if !errors.As(err, &ne) || ne.Status >= 500 {
				return err
			}
			for _, l := range batch { // isolate the failing links
				if _, err := imp.native(ctx, http.MethodPost, "/permissions", nil, l, nil); err != nil {
					lr.Skipped++
					imp.rep.issue("link", 0, "error", "%s %s→%s: %v", lt.Table, l["ownerId"], l["propertyId"], err)
				} else {
					lr.Imported++
				}
			}
			batch = batch[:0]
			return nil
		}
		for _, pr := range pairs {
			o, ok1 := imp.maps[lt.Owner][pr[0]]
			pp, ok2 := imp.maps[lt.Prop][pr[1]]
			if !ok1 || !ok2 {
				lr.Skipped++
				imp.rep.issue("link", pr[0], "warning", "%s (%d,%d): referenced object not imported", lt.Table, pr[0], pr[1])
				continue
			}
			batch = append(batch, obj{"ownerType": string(entityKinds[lt.Owner]), "ownerId": o.String(),
				"propertyType": string(entityKinds[lt.Prop]), "propertyId": pp.String()})
			if len(batch) == 500 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		if err := flush(); err != nil {
			return err
		}
	}
	return nil
}

// deviceOrders converts tc_device_order links into the order's device.
func (imp *importer) deviceOrders(ctx context.Context, pairs [][2]int64, lr *EntityReport) {
	assigned := map[int64]bool{}
	for _, pr := range pairs {
		d, ok1 := imp.maps["device"][pr[0]]
		o, ok2 := imp.maps["order"][pr[1]]
		if !ok1 || !ok2 || assigned[pr[1]] {
			lr.Skipped++
			continue
		}
		if _, err := imp.native(ctx, http.MethodPut, "/orders/"+o.String(), nil, obj{"deviceId": d.String()}, nil); err != nil {
			lr.Skipped++
			imp.rep.issue("link", pr[1], "error", "order %d device %d: %v", pr[1], pr[0], err)
			continue
		}
		assigned[pr[1]] = true
		lr.Imported++
	}
}

// importServer maps tc_servers to admin settings.
func (imp *importer) importServer(ctx context.Context) {
	rows := imp.rows["server"]
	if len(rows) == 0 {
		return
	}
	r := rows[0]
	set := obj{"registration": r.boolean("registration"), "server.readonly": r.boolean("readonly"),
		"server.deviceReadonly": r.boolean("devicereadonly"), "server.limitCommands": r.boolean("limitcommands"),
		"server.disableReports": r.boolean("disablereports"), "ui.forceSettings": r.boolean("forcesettings")}
	if r.f64("latitude") != 0 || r.f64("longitude") != 0 {
		set["map.defaultLatitude"], set["map.defaultLongitude"] = r.f64("latitude"), r.f64("longitude")
	}
	if z := r.i64("zoom"); z > 0 {
		set["map.defaultZoom"] = z
	}
	for col, key := range map[string]string{"mapurl": "map.tileUrl", "overlayurl": "map.overlayUrl", "poilayer": "map.poiLayer",
		"announcement": "server.announcement", "coordinateformat": "ui.coordinateFormat"} {
		if v := r.str(col); v != "" {
			set[key] = v
		}
	}
	for f, k := range serverAttrSettingKeys {
		if v, ok := r.Attrs[f]; ok {
			set[k] = v
		}
	}
	imp.rep.ent("server").Source = 1
	for k, v := range set { // one key at a time: invalid values are reported, not fatal
		if _, err := imp.native(ctx, http.MethodPut, "/admin/settings", nil, obj{k: v}, nil); err != nil {
			imp.rep.issue("server", r.ID, "warning", "setting %s=%v not applied: %v", k, v, err)
			continue
		}
		imp.rep.ent("server").Imported++
	}
	if r.str("map") != "" {
		imp.rep.issue("server", r.ID, "info", "default map layer %q: configure map.layers", r.str("map"))
	}
}

// ---------------------------------------------------------------- report rendering

// Markdown renders the import report.
func (r *ImportReport) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Traccar import report (%s)\n\n", r.Command)
	fmt.Fprintf(&b, "- dry run: %v\n- batch: `%s`\n- tenant: `%s`\n- source: `%v` (%v, last changeset `%v`, pinned %v)\n",
		r.DryRun, r.Batch, r.Tenant, r.Source["dsn"], r.Source["dialect"], r.Source["lastChangeset"], r.Source["pinned"])
	fmt.Fprintf(&b, "- target schema: %v\n- started %s, finished %s\n\n", r.Target["schemaVersion"], r.StartedAt.Format(time.RFC3339), r.FinishedAt.Format(time.RFC3339))
	b.WriteString("## Entities\n\n| entity | source | imported | skipped | remapped ids |\n|---|---|---|---|---|\n")
	for _, k := range sortedKeys(r.Entities) {
		e := r.Entities[k]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d |\n", k, e.Source, e.Imported, e.Skipped, e.Remapped)
	}
	b.WriteString("\n## Permission links\n\n| table | source | imported | skipped |\n|---|---|---|---|\n")
	for _, k := range sortedKeys(r.Links) {
		e := r.Links[k]
		fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", k, e.Source, e.Imported, e.Skipped)
	}
	b.WriteString("\n## History\n\n| stream | source | imported | skipped |\n|---|---|---|---|\n")
	for _, k := range sortedKeys(r.History) {
		e := r.History[k]
		fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", k, e.Source, e.Imported, e.Skipped)
	}
	if len(r.Unsupported) > 0 {
		b.WriteString("\n## Not imported (unsupported)\n\n| table | rows | reason |\n|---|---|---|\n")
		for _, u := range r.Unsupported {
			fmt.Fprintf(&b, "| %v | %v | %v |\n", u["table"], u["rows"], u["reason"])
		}
	}
	b.WriteString("\n## Credentials\n\n")
	for _, k := range sortedKeys(r.Credentials) {
		fmt.Fprintf(&b, "- %s: %v\n", k, r.Credentials[k])
	}
	b.WriteString("\n## Field mappings\n\n| field | source | target |\n|---|---|---|\n")
	for _, f := range r.FieldMappings {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", f["field"], f["source"], f["target"])
	}
	if len(r.Reconcile) > 0 {
		b.WriteString("\n## Reconciliation\n\n| check | ok | detail |\n|---|---|---|\n")
		for _, c := range r.Reconcile {
			fmt.Fprintf(&b, "| %s | %v | %s |\n", c.Name, c.OK, mdEscape(c.Detail))
		}
	}
	if len(r.Rollback) > 0 {
		b.WriteString("\n## Rollback\n\n")
		for _, k := range sortedKeys(r.Rollback) {
			fmt.Fprintf(&b, "- %s: %d\n", k, r.Rollback[k])
		}
	}
	if len(r.Issues) > 0 {
		b.WriteString("\n## Issues\n\n| entity | source id | severity | message |\n|---|---|---|---|\n")
		for _, i := range r.Issues {
			fmt.Fprintf(&b, "| %s | %d | %s | %s |\n", i.Entity, i.SourceID, i.Severity, mdEscape(i.Message))
		}
	}
	if len(r.Target) > 0 {
		b.WriteString("\n## Target\n\n")
		for _, k := range sortedKeys(r.Target) {
			fmt.Fprintf(&b, "- %s: %v\n", k, r.Target[k])
		}
	}
	return b.String()
}
