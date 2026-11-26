package admin

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
)

// StatsConsumerName is the durable outbox consumer feeding the statistics tables.
const StatsConsumerName = "admin.stats"

// Retention of aggregated statistics and of the consumer dedupe ledger.
const (
	DefaultStatsRetention = 730 * 24 * time.Hour
	statsDedupeRetention  = 14 * 24 * time.Hour
)

func conflictWith(msg string, details any) error {
	e := *httpx.ErrConflict
	e.Message = msg
	return e.WithDetails(details)
}

// StatsService implements server statistics (TC-26-006).
type StatsService struct {
	db        *database.DB
	devices   contracts.DeviceDirectory
	outbox    *outbox.Outbox
	version   string
	startedAt time.Time
	retention time.Duration
	now       func() time.Time
}

// HandlePosition is the admin.stats outbox handler. It counts each
// position.created envelope exactly once per tenant (dedupe ledger in the
// same transaction), per UTC day of the server receive time.
//
// No hot rows: the counter row is keyed (tenant, day, device, protocol) and
// the outbox partitions position.created by device, so concurrent workers
// (distinct partitions) never update the same row; the ledger insert is
// keyed by the random envelope id. Totals are aggregated at query time.
func (s *StatsService) HandlePosition(ctx context.Context, env eventbus.Envelope) error {
	var pc contracts.PositionCreated
	if err := env.Decode(&pc); err != nil {
		return outbox.Permanent(fmt.Errorf("admin.stats: decode: %w", err))
	}
	eventID, err := uuid.Parse(env.ID)
	if err != nil {
		return outbox.Permanent(errors.New("admin.stats: envelope id is not a UUID"))
	}
	tenant := env.Tenant()
	if tenant == uuid.Nil {
		tenant = pc.Position.TenantID
	}
	if tenant == uuid.Nil {
		tenant = pc.Device.TenantID
	}
	if tenant == uuid.Nil {
		return outbox.Permanent(errors.New("admin.stats: envelope without tenant"))
	}
	device := pc.Position.DeviceID
	if device == uuid.Nil {
		device = pc.Device.DeviceID
	}
	at := pc.Position.ServerTime
	if at.IsZero() {
		at = env.OccurredAt
	}
	day := at.UTC().Format("2006-01-02")
	proto := pc.Position.Protocol
	if len(proto) > 64 {
		proto = proto[:64]
	}
	return s.db.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO admin_stats_events (tenant_id, event_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, tenant, eventID)
		if err != nil {
			if database.IsForeignKeyViolation(err) {
				return outbox.Permanent(fmt.Errorf("admin.stats: unknown tenant: %w", err))
			}
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // already counted (at-least-once redelivery)
		}
		_, err = tx.Exec(ctx, `INSERT INTO admin_device_day_stats (tenant_id, day, device_id, protocol, messages) VALUES ($1,$2::date,$3,$4,1)
			ON CONFLICT (tenant_id, day, device_id, protocol) DO UPDATE SET messages = admin_device_day_stats.messages + 1`,
			tenant, day, device, proto)
		return err
	})
}

// PruneStats is the admin.stats-retention job.
func (s *StatsService) PruneStats(ctx context.Context) error {
	ret := s.retention
	if ret <= 0 {
		ret = DefaultStatsRetention
	}
	cutoffDay := s.now().Add(-ret).UTC().Format("2006-01-02")
	cutoffEvents := s.now().Add(-statsDedupeRetention)
	return s.db.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM admin_stats_events WHERE processed_at < $1`, cutoffEvents); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM admin_device_day_stats WHERE day < $1::date`, cutoffDay)
		return err
	})
}

// DayStats mirrors the meaningful fields of upstream Statistics
// (Traccar v6.17.0 (Apache-2.0) src/main/java/org/traccar/model/Statistics.java@45ae7321):
// captureTime → day, activeDevices, messagesStored, protocols.
type DayStats struct {
	Day            string           `json:"day"`
	ActiveDevices  int64            `json:"activeDevices"`
	MessagesStored int64            `json:"messagesStored"`
	Protocols      map[string]int64 `json:"protocols"`
}

// RuntimeStats describes this process.
type RuntimeStats struct {
	Version         string    `json:"version"`
	GoVersion       string    `json:"goVersion"`
	StartedAt       time.Time `json:"startedAt"`
	UptimeSeconds   int64     `json:"uptimeSeconds"`
	Goroutines      int       `json:"goroutines"`
	NumCPU          int       `json:"numCpu"`
	HeapAllocBytes  uint64    `json:"heapAllocBytes"`
	SysBytes        uint64    `json:"sysBytes"`
	OutboxProcessed uint64    `json:"outboxProcessed"`
	OutboxFailed    uint64    `json:"outboxFailed"`
}

// Statistics is the GET /admin/statistics response.
type Statistics struct {
	GeneratedAt    time.Time    `json:"generatedAt"`
	From           string       `json:"from"`
	To             string       `json:"to"`
	Tenants        int64        `json:"tenants"`
	Devices        *int64       `json:"devices,omitempty"`
	DevicesOnline  *int64       `json:"devicesOnline,omitempty"`
	MessagesStored int64        `json:"messagesStored"`
	Days           []DayStats   `json:"days"`
	Runtime        RuntimeStats `json:"runtime"`
}

// StatsQuery selects the day range (inclusive, UTC) and optional tenant.
type StatsQuery struct {
	From, To time.Time
	TenantID *uuid.UUID
}

// MaxStatsDays bounds statistics queries.
const MaxStatsDays = 366

// Get returns server statistics (server administrators only).
func (s *StatsService) Get(ctx context.Context, q StatsQuery) (Statistics, error) {
	if _, err := auth.RequireServerAdmin(ctx); err != nil {
		return Statistics{}, err
	}
	now := s.now().UTC()
	if q.To.IsZero() {
		q.To = now
	}
	if q.From.IsZero() {
		q.From = q.To.AddDate(0, 0, -29)
	}
	from := q.From.UTC().Truncate(24 * time.Hour)
	to := q.To.UTC().Truncate(24 * time.Hour)
	if to.Before(from) {
		return Statistics{}, httpx.Invalid("to", "must not be before from")
	}
	if to.Sub(from) > (MaxStatsDays-1)*24*time.Hour {
		return Statistics{}, httpx.Invalid("to", fmt.Sprintf("range exceeds %d days", MaxStatsDays))
	}
	st := Statistics{GeneratedAt: now, From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Days: []DayStats{}}
	byDay := map[string]*DayStats{}
	day := func(d string) *DayStats {
		if x, ok := byDay[d]; ok {
			return x
		}
		x := &DayStats{Day: d, Protocols: map[string]int64{}}
		byDay[d] = x
		return x
	}
	var tenantIDs []uuid.UUID
	err := s.db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		targs := []any{from, to}
		tcond := ""
		if q.TenantID != nil {
			targs = append(targs, *q.TenantID)
			tcond = " AND tenant_id = $3"
		}
		rows, err := tx.Query(ctx, `SELECT to_char(day,'YYYY-MM-DD'), protocol, sum(messages)::bigint FROM admin_device_day_stats
			WHERE day BETWEEN $1::date AND $2::date AND messages > 0`+tcond+` GROUP BY day, protocol`, targs...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d, proto string
			var n int64
			if err := rows.Scan(&d, &proto, &n); err != nil {
				rows.Close()
				return err
			}
			x := day(d)
			x.MessagesStored += n
			if proto == "" {
				proto = "unknown"
			}
			x.Protocols[proto] += n
			st.MessagesStored += n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ctx, `SELECT to_char(day,'YYYY-MM-DD'), count(DISTINCT device_id) FROM admin_device_day_stats
			WHERE day BETWEEN $1::date AND $2::date AND device_id <> '00000000-0000-0000-0000-000000000000'`+tcond+` GROUP BY day`, targs...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var d string
			var n int64
			if err := rows.Scan(&d, &n); err != nil {
				rows.Close()
				return err
			}
			day(d).ActiveDevices = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		trows, err := tx.Query(ctx, `SELECT id FROM tenants ORDER BY id`)
		if err != nil {
			return err
		}
		defer trows.Close()
		for trows.Next() {
			var id uuid.UUID
			if err := trows.Scan(&id); err != nil {
				return err
			}
			tenantIDs = append(tenantIDs, id)
		}
		return trows.Err()
	})
	if err != nil {
		return Statistics{}, err
	}
	st.Tenants = int64(len(tenantIDs))
	for _, x := range byDay {
		st.Days = append(st.Days, *x)
	}
	sort.Slice(st.Days, func(i, j int) bool { return st.Days[i].Day < st.Days[j].Day })
	if s.devices != nil {
		var total, online int64
		for _, t := range tenantIDs {
			if q.TenantID != nil && *q.TenantID != t {
				continue
			}
			devs, err := s.devices.ListAll(ctx, t)
			if err != nil {
				return Statistics{}, fmt.Errorf("admin: count devices: %w", err)
			}
			total += int64(len(devs))
			for _, d := range devs {
				if d.Status == contracts.StatusOnline {
					online++
				}
			}
		}
		st.Devices, st.DevicesOnline = &total, &online
	}
	st.Runtime = s.runtime()
	return st, nil
}

func (s *StatsService) runtime() RuntimeStats {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	r := RuntimeStats{Version: s.version, GoVersion: runtime.Version(), StartedAt: s.startedAt.UTC(),
		Goroutines: runtime.NumGoroutine(), NumCPU: runtime.NumCPU(), HeapAllocBytes: ms.HeapAlloc, SysBytes: ms.Sys}
	if !s.startedAt.IsZero() {
		r.UptimeSeconds = int64(s.now().Sub(s.startedAt).Seconds())
	}
	if s.outbox != nil {
		r.OutboxProcessed, r.OutboxFailed = s.outbox.Counters()
	}
	return r
}
