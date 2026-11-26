package reports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/httpx"
)

// Schedule frequencies.
const (
	EveryDaily   = "daily"
	EveryWeekly  = "weekly"
	EveryMonthly = "monthly"
)

const (
	maxRecipients    = 20
	maxDueSchedules  = 50
	maxMailAttachMiB = 20
)

// Schedule is a scheduled e-mailed report.
type Schedule struct {
	ID         uuid.UUID    `json:"id"`
	LegacyID   int64        `json:"legacyId"`
	OwnerID    uuid.UUID    `json:"ownerId"`
	Name       string       `json:"name"`
	Kind       Kind         `json:"kind"`
	Filters    FiltersInput `json:"filters"`
	Format     Format       `json:"format"`
	CalendarID *uuid.UUID   `json:"calendarId,omitempty"`
	Every      string       `json:"every"`
	Timezone   string       `json:"timezone"`
	Recipients []string     `json:"recipients"`
	Enabled    bool         `json:"enabled"`
	NextRunAt  time.Time    `json:"nextRunAt"`
	LastRunAt  *time.Time   `json:"lastRunAt,omitempty"`
	LastStatus *string      `json:"lastStatus,omitempty"`
	LastError  *string      `json:"lastError,omitempty"`
	LastFrom   *time.Time   `json:"lastFrom,omitempty"`
	LastTo     *time.Time   `json:"lastTo,omitempty"`
	CreatedAt  time.Time    `json:"createdAt"`
	UpdatedAt  time.Time    `json:"updatedAt"`
}

// ScheduleInput is the POST/PUT body (PUT replaces the definition).
type ScheduleInput struct {
	Name       string       `json:"name"`
	Kind       Kind         `json:"kind"`
	Filters    FiltersInput `json:"filters"`
	Format     Format       `json:"format"`
	CalendarID *uuid.UUID   `json:"calendarId"`
	Every      string       `json:"every"`
	Recipients []string     `json:"recipients"`
	Enabled    *bool        `json:"enabled"`
}

const scheduleCols = `id, legacy_id, owner_id, name, kind, filters, format, calendar_id, every, timezone, recipients, enabled,
	next_run_at, last_run_at, last_status, last_error, last_from, last_to, created_at, updated_at`

func scanSchedule(row pgx.Row) (*Schedule, error) {
	var sc Schedule
	var filters []byte
	if err := row.Scan(&sc.ID, &sc.LegacyID, &sc.OwnerID, &sc.Name, &sc.Kind, &filters, &sc.Format, &sc.CalendarID, &sc.Every,
		&sc.Timezone, &sc.Recipients, &sc.Enabled, &sc.NextRunAt, &sc.LastRunAt, &sc.LastStatus, &sc.LastError, &sc.LastFrom,
		&sc.LastTo, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(filters, &sc.Filters); err != nil {
		return nil, fmt.Errorf("reports: decode schedule filters: %w", err)
	}
	return &sc, nil
}

// validate normalizes and checks a schedule definition.
func (s *Service) validateSchedule(in *ScheduleInput, defaultTZ string) (Filters, error) {
	var v httpx.Validation
	in.Name = strings.TrimSpace(in.Name)
	v.Check(utf8.RuneCountInString(in.Name) <= 200, "name", "at most 200 characters")
	v.Check(in.Kind.Valid(), "kind", "unknown report kind")
	if in.Format == "" {
		in.Format = FormatXLSX
	}
	v.Check(in.Format.Valid(), "format", "must be json, csv or xlsx")
	switch in.Every {
	case EveryDaily, EveryWeekly, EveryMonthly:
	default:
		v.Add("every", "must be daily, weekly or monthly")
	}
	if len(in.Recipients) == 0 {
		v.Add("recipients", "at least one recipient is required")
	}
	v.Check(len(in.Recipients) <= maxRecipients, "recipients", fmt.Sprintf("at most %d recipients", maxRecipients))
	seen := map[string]bool{}
	clean := make([]string, 0, len(in.Recipients))
	for _, r := range in.Recipients {
		a, err := mail.ParseAddress(strings.TrimSpace(r))
		if err != nil || a.Name != "" || strings.ContainsAny(a.Address, "\r\n") {
			v.Add("recipients", "invalid e-mail address "+r)
			continue
		}
		addr := strings.ToLower(a.Address)
		if !seen[addr] {
			seen[addr] = true
			clean = append(clean, addr)
		}
	}
	in.Recipients = clean
	if err := v.Err(); err != nil {
		return Filters{}, err
	}
	return in.Filters.Resolve(in.Kind, resolveOpts{defaultTZ: defaultTZ, noRange: true})
}

// authorizeSchedule checks the device selection and calendar for p.
func (s *Service) authorizeSchedule(ctx context.Context, p *auth.Principal, in ScheduleInput, f Filters) error {
	if _, err := s.resolveDevices(ctx, p, f); err != nil {
		return err
	}
	if err := s.checkObjects(ctx, p, f); err != nil {
		return err
	}
	if in.CalendarID != nil && s.d.Access != nil {
		if err := s.d.Access.CanRead(ctx, p, auth.ObjCalendar, *in.CalendarID); err != nil {
			return httpx.Invalid("calendarId", "calendar not found")
		}
	}
	return nil
}

// CreateSchedule creates a scheduled report owned by the caller.
func (s *Service) CreateSchedule(ctx context.Context, in ScheduleInput) (*Schedule, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if s.d.Access == nil {
		return nil, httpx.Unavailable("permissions not available")
	}
	prefs := s.prefs(ctx, p)
	f, err := s.validateSchedule(&in, prefs.Location.String())
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSchedule(ctx, p, in, f); err != nil {
		return nil, err
	}
	snap, err := json.Marshal(newSnapshot(p, prefs))
	if err != nil {
		return nil, err
	}
	fb, err := json.Marshal(storedFilters(in.Filters, f))
	if err != nil {
		return nil, err
	}
	enabled := in.Enabled == nil || *in.Enabled
	next := NextBoundary(s.d.Now(), in.Every, f.Location())
	var out *Schedule
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		sc, err := scanSchedule(tx.QueryRow(ctx, `INSERT INTO report_schedules (tenant_id, owner_id, principal, name, kind, filters,
			format, calendar_id, every, timezone, recipients, enabled, next_run_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+scheduleCols,
			p.TenantID, p.UserID, snap, in.Name, in.Kind, fb, in.Format, in.CalendarID, in.Every, f.Timezone, in.Recipients, enabled, next))
		if err != nil {
			return err
		}
		out = sc
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjReport, sc.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "report.schedule.create", string(auth.ObjReport), sc.ID.String())
		e.Details = map[string]any{"kind": in.Kind, "every": in.Every, "recipients": len(in.Recipients)}
		return audit.Record(ctx, tx, e)
	})
	return out, err
}

// storedFilters keeps the validated wire filters (timezone resolved).
func storedFilters(in FiltersInput, f Filters) FiltersInput {
	return FiltersInput{DeviceIDs: f.DeviceIDs, GroupIDs: f.GroupIDs, Timezone: f.Timezone, Types: f.Types,
		Alarms: f.Alarms, GeofenceIDs: f.GeofenceIDs, DriverIDs: f.DriverIDs, Keys: f.Keys, Daily: in.Daily}
}

// ListSchedules returns visible scheduled reports.
func (s *Service) ListSchedules(ctx context.Context, page httpx.Page) ([]*Schedule, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	if s.d.Access == nil {
		return nil, "", httpx.Unavailable("permissions not available")
	}
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjReport)
	if err != nil {
		return nil, "", err
	}
	if !all && len(ids) == 0 {
		return []*Schedule{}, "", nil
	}
	var out []*Schedule
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+scheduleCols+` FROM report_schedules WHERE tenant_id=$1 AND ($2 OR id = ANY($3))
			ORDER BY created_at, id LIMIT $4 OFFSET $5`, p.TenantID, all, ids, page.Limit+1, page.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			sc, err := scanSchedule(rows)
			if err != nil {
				return err
			}
			out = append(out, sc)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	next := page.Next(len(out))
	return httpx.Trim(out, page), next, nil
}

// GetSchedule returns one visible scheduled report.
func (s *Service) GetSchedule(ctx context.Context, id uuid.UUID) (*Schedule, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if s.d.Access == nil {
		return nil, httpx.Unavailable("permissions not available")
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjReport, id); err != nil {
		return nil, httpx.NotFound("scheduled report")
	}
	var sc *Schedule
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		sc, err = scanSchedule(tx.QueryRow(ctx, `SELECT `+scheduleCols+` FROM report_schedules WHERE tenant_id=$1 AND id=$2`, p.TenantID, id))
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("scheduled report")
	}
	return sc, err
}

// UpdateSchedule replaces a schedule definition.
func (s *Service) UpdateSchedule(ctx context.Context, id uuid.UUID, in ScheduleInput) (*Schedule, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if s.d.Access == nil {
		return nil, httpx.Unavailable("permissions not available")
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjReport, id); err != nil {
		return nil, httpx.NotFound("scheduled report")
	}
	prefs := s.prefs(ctx, p)
	f, err := s.validateSchedule(&in, prefs.Location.String())
	if err != nil {
		return nil, err
	}
	if err := s.authorizeSchedule(ctx, p, in, f); err != nil {
		return nil, err
	}
	fb, err := json.Marshal(storedFilters(in.Filters, f))
	if err != nil {
		return nil, err
	}
	next := NextBoundary(s.d.Now(), in.Every, f.Location())
	var out *Schedule
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		// The owner's snapshot is refreshed when the owner edits; other
		// editors never escalate the schedule to their own permissions.
		var snap []byte
		if sn, err := json.Marshal(newSnapshot(p, prefs)); err == nil {
			snap = sn
		}
		sc, err := scanSchedule(tx.QueryRow(ctx, `UPDATE report_schedules SET name=$3, kind=$4, filters=$5, format=$6,
			calendar_id=$7, every=$8, timezone=$9, recipients=$10, enabled=coalesce($11, enabled), next_run_at=$12,
			principal = CASE WHEN owner_id=$13 THEN $14::jsonb ELSE principal END, updated_at=now()
			WHERE tenant_id=$1 AND id=$2 RETURNING `+scheduleCols,
			p.TenantID, id, in.Name, in.Kind, fb, in.Format, in.CalendarID, in.Every, f.Timezone, in.Recipients, in.Enabled,
			next, p.UserID, snap))
		if err != nil {
			return err
		}
		out = sc
		return audit.Record(ctx, tx, audit.FromContext(ctx, "report.schedule.update", string(auth.ObjReport), id.String()))
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("scheduled report")
	}
	return out, err
}

// DeleteSchedule deletes a schedule and its permission links.
func (s *Service) DeleteSchedule(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if s.d.Access == nil {
		return httpx.Unavailable("permissions not available")
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjReport, id); err != nil {
		return httpx.NotFound("scheduled report")
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM report_schedules WHERE tenant_id=$1 AND id=$2`, p.TenantID, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjReport, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "report.schedule.delete", string(auth.ObjReport), id.String()))
	})
	if database.IsNoRows(err) {
		return httpx.NotFound("scheduled report")
	}
	return err
}

// ---------------------------------------------------------------- periods

func floorBoundary(t time.Time, every string, loc *time.Location) time.Time {
	l := t.In(loc)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	switch every {
	case EveryWeekly:
		return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	case EveryMonthly:
		return time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
	}
	return day
}

func addPeriod(t time.Time, every string, n int) time.Time {
	switch every {
	case EveryWeekly:
		return t.AddDate(0, 0, 7*n)
	case EveryMonthly:
		return t.AddDate(0, n, 0)
	}
	return t.AddDate(0, 0, n)
}

// NextBoundary returns the first period boundary (local midnight; Monday for
// weekly; the 1st for monthly) strictly after t in loc.
func NextBoundary(t time.Time, every string, loc *time.Location) time.Time {
	return addPeriod(floorBoundary(t, every, loc), every, 1).UTC()
}

// CompletedPeriod returns the latest fully elapsed period at now: the
// period ending at the last boundary <= now.
func CompletedPeriod(now time.Time, every string, loc *time.Location) (from, to time.Time) {
	end := floorBoundary(now, every, loc)
	return addPeriod(end, every, -1).UTC(), end.UTC()
}

// ---------------------------------------------------------------- runner

type dueSchedule struct {
	tenant     uuid.UUID
	id         uuid.UUID
	snap       snapshot
	kind       Kind
	filters    FiltersInput
	format     Format
	calendarID *uuid.UUID
	every      string
	timezone   string
	recipients []string
	from, to   time.Time
}

// RunDueSchedules claims due schedules (advancing next_run_at first so a
// crash never sends twice), then generates and mails each completed period.
// When several periods were missed only the latest one is sent.
// TrackCore counterpart of Traccar v6.17.0 schedule/TaskReports.java and
// reports/common/ReportMailer.java (report attached instead of linked).
func (s *Service) RunDueSchedules(ctx context.Context) (int, error) {
	now := s.d.Now()
	var due []dueSchedule
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT tenant_id, id, principal, kind, filters, format, calendar_id, every, timezone, recipients
			FROM report_schedules WHERE enabled AND next_run_at <= $1 ORDER BY next_run_at LIMIT $2 FOR UPDATE SKIP LOCKED`,
			now, maxDueSchedules)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d dueSchedule
			var snap, filters []byte
			if err := rows.Scan(&d.tenant, &d.id, &snap, &d.kind, &filters, &d.format, &d.calendarID, &d.every, &d.timezone, &d.recipients); err != nil {
				rows.Close()
				return err
			}
			if err := errors.Join(json.Unmarshal(snap, &d.snap), json.Unmarshal(filters, &d.filters)); err != nil {
				s.log.Error("corrupt scheduled report", "schedule", d.id, "err", err)
			}
			due = append(due, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range due {
			loc, err := loadLocation(due[i].timezone)
			if err != nil {
				loc = time.UTC
			}
			due[i].from, due[i].to = CompletedPeriod(now, due[i].every, loc)
			if _, err := tx.Exec(ctx, `UPDATE report_schedules SET next_run_at=$3 WHERE tenant_id=$1 AND id=$2`,
				due[i].tenant, due[i].id, NextBoundary(now, due[i].every, loc)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, d := range due {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		status, msg := s.executeSchedule(ctx, d)
		s.recordRun(ctx, d, status, msg)
	}
	return len(due), nil
}

func (s *Service) executeSchedule(ctx context.Context, d dueSchedule) (status, msg string) {
	if d.snap.Principal.TenantID != d.tenant {
		return "failure", "schedule owner does not belong to the schedule tenant"
	}
	p := d.snap.Principal
	p.Method = auth.MethodSystem
	sctx := auth.WithPrincipal(httpx.WithRequestID(ctx, "report-schedule-"+d.id.String()), &p)
	if d.calendarID != nil {
		if s.d.Calendars == nil {
			return "failure", "calendars module not available"
		}
		active, err := s.d.Calendars.Active(sctx, d.tenant, d.calendarID, d.from)
		if err != nil {
			s.log.Warn("scheduled report calendar check failed", "schedule", d.id, "err", err)
			return "failure", "calendar evaluation failed"
		}
		if !active {
			return "skipped", "calendar inactive for period"
		}
	}
	if s.d.Mailer == nil {
		return "failure", "mailer not configured"
	}
	in := d.filters
	in.From, in.To, in.Period = d.from.Format(time.RFC3339), d.to.Format(time.RFC3339), ""
	f, err := in.Resolve(d.kind, resolveOpts{defaultTZ: d.timezone, now: s.d.Now()})
	if err != nil {
		return "failure", publicMessage(err)
	}
	limitErr := ErrRowLimit.WithDetails(map[string]any{"limit": s.d.Config.MaxRows})
	rep, err := s.generate(sctx, &p, d.kind, f, &budget{limit: s.d.Config.MaxRows, err: limitErr}, s.d.Config.MaxRows*4, nil)
	if err != nil {
		s.log.Warn("scheduled report generation failed", "schedule", d.id, "err", err)
		return "failure", publicMessage(err)
	}
	prefs := d.snap.prefs(d.timezone)
	var buf bytes.Buffer
	if err := Render(&buf, rep, d.format, prefs); err != nil {
		return "failure", "failed to render report"
	}
	if buf.Len() > maxMailAttachMiB<<20 {
		return "failure", fmt.Sprintf("report attachment exceeds %d MiB; use background jobs", maxMailAttachMiB)
	}
	lang := prefs.Language
	title := tr(lang, "kind."+string(d.kind))
	fromS := d.from.In(prefs.Location).Format("2006-01-02")
	toS := d.to.Add(-time.Second).In(prefs.Location).Format("2006-01-02")
	m := contracts.Mail{
		To:          d.recipients,
		Subject:     fmt.Sprintf(tr(lang, "mail.subject"), title, fromS, toS),
		Text:        fmt.Sprintf(tr(lang, "mail.body"), title, fromS, toS, prefs.Location.String()),
		Attachments: []contracts.Attachment{{Name: FileName(rep, d.format), ContentType: d.format.ContentType(), Data: buf.Bytes()}},
	}
	if err := s.d.Mailer.SendMail(sctx, m); err != nil {
		s.log.Warn("scheduled report mail failed", "schedule", d.id, "err", err)
		return "failure", "mail delivery failed: " + truncate(err.Error(), 300)
	}
	return "success", ""
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func (s *Service) recordRun(ctx context.Context, d dueSchedule, status, msg string) {
	wctx := context.WithoutCancel(ctx)
	err := s.d.DB.Tx(wctx, database.Tenant(d.tenant), func(tx pgx.Tx) error {
		if _, err := tx.Exec(wctx, `UPDATE report_schedules SET last_run_at=$3, last_status=$4, last_error=nullif($5,''),
			last_from=$6, last_to=$7 WHERE tenant_id=$1 AND id=$2`, d.tenant, d.id, s.d.Now(), status, msg, d.from, d.to); err != nil {
			return err
		}
		e := audit.Entry{TenantID: d.tenant, ActorType: "system", ActorID: d.snap.Principal.UserID, Action: "report.schedule.run",
			ObjectType: string(auth.ObjReport), ObjectID: d.id.String(), Outcome: audit.Success,
			Details: map[string]any{"status": status, "from": d.from, "to": d.to, "recipients": len(d.recipients)}}
		if status == "failure" {
			e.Outcome = audit.Failure
			e.Details["error"] = msg
		}
		return audit.Record(wctx, tx, e)
	})
	if err != nil {
		s.log.Error("scheduled report status not recorded", "schedule", d.id, "err", err)
	}
}
