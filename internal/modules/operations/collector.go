package operations

import (
	"context"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"trackcore/internal/core/config"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
	"trackcore/internal/webassets"
)

// Volume is a filesystem path whose free space is exported.
type Volume struct {
	Name string // low-cardinality label: data|media|backups|reports
	Path string
}

// Volumes returns the persistent paths from configuration.
func Volumes(c config.Config) []Volume {
	vs := []Volume{{"data", c.Server.DataDir}}
	if c.Media.Storage == "local" && c.Media.Path != "" {
		vs = append(vs, Volume{"media", c.Media.Path})
	}
	if c.Backup.Path != "" {
		vs = append(vs, Volume{"backups", c.Backup.Path})
	}
	if c.Server.DataDir != "" {
		vs = append(vs, Volume{"reports", filepath.Join(c.Server.DataDir, "reports")})
	}
	return vs
}

// CollectorSources are the runtime objects observed on scrape (all optional).
type CollectorSources struct {
	Version   string
	DB        *database.DB
	Outbox    *outbox.Outbox
	Scheduler *scheduler.Scheduler
	Bus       *eventbus.Bus
	Volumes   []Volume
	UI        webassets.BuildStatus
	Probes    *Prober
	Now       func() time.Time
	// QueryTimeout bounds the database queries of one scrape (default 2s);
	// CacheTTL caches their results (default 10s) so frequent scrapes do
	// not load the database.
	QueryTimeout time.Duration
	CacheTTL     time.Duration
	// statFS overrides disk statistics (tests).
	statFS func(path string) (free, total uint64, err error)
}

// Collector exports operational gauges that are computed on scrape:
// build info, DB pool, outbox depth/lag, event bus drops, scheduled job
// health, disk space and external provider reachability. Labels stay
// low-cardinality (consumer, job, volume and provider names are bounded
// static sets; never device or tenant IDs).
type Collector struct {
	s CollectorSources

	buildInfo, uiEmbedded                                *prometheus.Desc
	poolConns, poolEmptyAcquire, poolAcquireWait         *prometheus.Desc
	outboxRows, outboxLag, outboxProcessed, outboxFailed *prometheus.Desc
	busSent, busDropped, busSubs                         *prometheus.Desc
	jobLastRun, jobLastSuccess, jobDuration, jobRuns     *prometheus.Desc
	diskFree, diskTotal                                  *prometheus.Desc
	providerUp, providerLatency                          *prometheus.Desc
	scrapeErrors                                         *prometheus.Desc

	mu       sync.Mutex
	cachedAt time.Time
	queue    []outbox.Stats
	jobs     []scheduler.JobStatus
	errCount float64
}

// NewCollector creates the collector; register it on metrics.Registry.
func NewCollector(s CollectorSources) *Collector {
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.QueryTimeout <= 0 {
		s.QueryTimeout = 2 * time.Second
	}
	if s.CacheTTL <= 0 {
		s.CacheTTL = 10 * time.Second
	}
	if s.statFS == nil {
		s.statFS = statFS
	}
	d := func(name, help string, labels ...string) *prometheus.Desc {
		return prometheus.NewDesc(name, help, labels, nil)
	}
	return &Collector{s: s,
		buildInfo:        d("trackcore_build_info", "Build information (value is always 1)", "version", "go_version"),
		uiEmbedded:       d("trackcore_ui_embedded", "1 when a real web UI build is embedded, 0 for the placeholder"),
		poolConns:        d("trackcore_db_pool_connections", "Database pool connections by state", "state"),
		poolEmptyAcquire: d("trackcore_db_pool_empty_acquire_total", "Acquires that had to wait for a connection"),
		poolAcquireWait:  d("trackcore_db_pool_acquire_wait_seconds_total", "Cumulative time spent acquiring connections"),
		outboxRows:       d("trackcore_outbox_rows", "Outbox rows not yet done by consumer and status", "consumer", "status"),
		outboxLag:        d("trackcore_outbox_lag_seconds", "Age of the oldest pending/leased outbox row", "consumer"),
		outboxProcessed:  d("trackcore_outbox_processed_total", "Outbox handler successes since start"),
		outboxFailed:     d("trackcore_outbox_failed_total", "Outbox handler failures since start"),
		busSent:          d("trackcore_eventbus_sent_total", "Live events delivered to subscribers"),
		busDropped:       d("trackcore_eventbus_dropped_total", "Live events dropped for slow subscribers"),
		busSubs:          d("trackcore_eventbus_subscribers", "Live event subscribers"),
		jobLastRun:       d("trackcore_job_last_run_timestamp_seconds", "Last run of a scheduled job (unix time)", "job"),
		jobLastSuccess:   d("trackcore_job_last_success", "1 when the last run of a scheduled job succeeded", "job"),
		jobDuration:      d("trackcore_job_last_duration_seconds", "Duration of the last run of a scheduled job", "job"),
		jobRuns:          d("trackcore_job_runs", "Persisted run count of a scheduled job", "job"),
		diskFree:         d("trackcore_disk_free_bytes", "Free bytes available to TrackCore on a persistent volume", "volume"),
		diskTotal:        d("trackcore_disk_total_bytes", "Size of a persistent volume", "volume"),
		providerUp:       d("trackcore_external_provider_up", "1 when the external provider was reachable at the last probe", "provider"),
		providerLatency:  d("trackcore_external_provider_probe_seconds", "TCP connect latency of the last provider probe", "provider"),
		scrapeErrors:     d("trackcore_operations_scrape_errors_total", "Failed database reads while collecting operational metrics"),
	}
}

// Describe implements prometheus.Collector.
func (c *Collector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{c.buildInfo, c.uiEmbedded, c.poolConns, c.poolEmptyAcquire, c.poolAcquireWait,
		c.outboxRows, c.outboxLag, c.outboxProcessed, c.outboxFailed, c.busSent, c.busDropped, c.busSubs,
		c.jobLastRun, c.jobLastSuccess, c.jobDuration, c.jobRuns, c.diskFree, c.diskTotal, c.providerUp,
		c.providerLatency, c.scrapeErrors} {
		ch <- d
	}
}

func (c *Collector) refresh() ([]outbox.Stats, []scheduler.JobStatus, float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.s.Now()
	if !c.cachedAt.IsZero() && now.Sub(c.cachedAt) < c.s.CacheTTL {
		return c.queue, c.jobs, c.errCount
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.s.QueryTimeout)
	defer cancel()
	if c.s.Outbox != nil {
		if q, err := c.s.Outbox.QueueStats(ctx); err == nil {
			c.queue = q
		} else {
			c.errCount++
		}
	}
	if c.s.Scheduler != nil {
		if j, err := c.s.Scheduler.List(ctx); err == nil {
			c.jobs = j
		} else {
			c.errCount++
		}
	}
	c.cachedAt = now
	return c.queue, c.jobs, c.errCount
}

// Collect implements prometheus.Collector.
func (c *Collector) Collect(ch chan<- prometheus.Metric) {
	g := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, labels...)
	}
	ctr := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.CounterValue, v, labels...)
	}
	version := c.s.Version
	if version == "" {
		version = "dev"
	}
	g(c.buildInfo, 1, version, runtime.Version())
	ui := 0.0
	if c.s.UI.Present && !c.s.UI.Placeholder {
		ui = 1
	}
	g(c.uiEmbedded, ui)

	if c.s.DB != nil && c.s.DB.Pool != nil {
		st := c.s.DB.Pool.Stat()
		g(c.poolConns, float64(st.AcquiredConns()), "acquired")
		g(c.poolConns, float64(st.IdleConns()), "idle")
		g(c.poolConns, float64(st.TotalConns()), "total")
		g(c.poolConns, float64(st.MaxConns()), "max")
		ctr(c.poolEmptyAcquire, float64(st.EmptyAcquireCount()))
		ctr(c.poolAcquireWait, st.AcquireDuration().Seconds())
	}
	queue, jobs, errs := c.refresh()
	ctr(c.scrapeErrors, errs)
	if c.s.Outbox != nil {
		for _, q := range queue {
			g(c.outboxRows, float64(q.Pending), q.Consumer, "pending")
			g(c.outboxRows, float64(q.Leased), q.Consumer, "leased")
			g(c.outboxRows, float64(q.Dead), q.Consumer, "dead")
			g(c.outboxLag, q.LagSec, q.Consumer)
		}
		p, f := c.s.Outbox.Counters()
		ctr(c.outboxProcessed, float64(p))
		ctr(c.outboxFailed, float64(f))
	}
	if c.s.Bus != nil {
		sent, dropped, subs := c.s.Bus.Stats()
		ctr(c.busSent, float64(sent))
		ctr(c.busDropped, float64(dropped))
		g(c.busSubs, float64(subs))
	}
	for _, j := range jobs {
		if j.LastRunAt != nil {
			g(c.jobLastRun, float64(j.LastRunAt.Unix()), j.Name)
		}
		if j.LastStatus != nil {
			ok := 0.0
			if *j.LastStatus == "success" {
				ok = 1
			}
			g(c.jobLastSuccess, ok, j.Name)
		}
		if j.LastDurationMs != nil {
			g(c.jobDuration, float64(*j.LastDurationMs)/1000, j.Name)
		}
		g(c.jobRuns, float64(j.RunCount), j.Name)
	}
	seen := map[string]bool{}
	for _, v := range c.s.Volumes {
		if v.Path == "" || seen[v.Name] {
			continue
		}
		seen[v.Name] = true
		free, total, err := c.s.statFS(nearestExisting(v.Path))
		if err != nil {
			continue
		}
		g(c.diskFree, float64(free), v.Name)
		g(c.diskTotal, float64(total), v.Name)
	}
	if c.s.Probes != nil {
		for _, p := range c.s.Probes.Providers() {
			if p.Up == nil {
				continue
			}
			up := 0.0
			if *p.Up {
				up = 1
			}
			g(c.providerUp, up, p.Name)
			g(c.providerLatency, float64(p.LatencyMs)/1000, p.Name)
		}
	}
}

// nearestExisting walks up to the closest existing directory so that a
// not-yet-created path (e.g. data/reports) still reports its filesystem.
func nearestExisting(p string) string {
	p = filepath.Clean(p)
	for i := 0; i < 64; i++ {
		if exists(p) {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
	return p
}
