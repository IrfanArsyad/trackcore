// Package metrics exposes a Prometheus registry and the shared collectors
// used across modules. Labels are kept low-cardinality (no device IDs).
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics bundles the registry and common instruments.
type Metrics struct {
	Registry *prometheus.Registry

	HTTPRequests  *prometheus.CounterVec
	HTTPDuration  *prometheus.HistogramVec
	GatewayConns  *prometheus.GaugeVec
	GatewayFrames *prometheus.CounterVec
	GatewayErrors *prometheus.CounterVec
	GatewayBytes  *prometheus.CounterVec
	Positions     *prometheus.CounterVec
	IngestLatency prometheus.Histogram
	EventsCreated *prometheus.CounterVec
	WSClients     prometheus.Gauge
	WSDropped     prometheus.Counter
	Notifications *prometheus.CounterVec
	Commands      *prometheus.CounterVec
	Forwarded     *prometheus.CounterVec
	JobRuns       *prometheus.CounterVec
}

// New creates the registry with Go/process collectors.
func New() *Metrics {
	r := prometheus.NewRegistry()
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	m := &Metrics{
		Registry:      r,
		HTTPRequests:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_http_requests_total", Help: "HTTP requests"}, []string{"method", "route", "status"}),
		HTTPDuration:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "trackcore_http_request_duration_seconds", Help: "HTTP latency", Buckets: prometheus.DefBuckets}, []string{"method", "route"}),
		GatewayConns:  prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "trackcore_gateway_connections", Help: "Open device connections"}, []string{"protocol", "transport"}),
		GatewayFrames: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_gateway_frames_total", Help: "Decoded frames"}, []string{"protocol", "result"}),
		GatewayErrors: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_gateway_errors_total", Help: "Gateway errors"}, []string{"protocol", "kind"}),
		GatewayBytes:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_gateway_bytes_total", Help: "Gateway bytes"}, []string{"protocol", "direction"}),
		Positions:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_positions_total", Help: "Positions by outcome"}, []string{"outcome"}),
		IngestLatency: prometheus.NewHistogram(prometheus.HistogramOpts{Name: "trackcore_ingest_duration_seconds", Help: "Decode-to-commit latency", Buckets: []float64{.001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5}}),
		EventsCreated: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_events_total", Help: "Domain events created"}, []string{"type"}),
		WSClients:     prometheus.NewGauge(prometheus.GaugeOpts{Name: "trackcore_ws_clients", Help: "Connected WebSocket clients"}),
		WSDropped:     prometheus.NewCounter(prometheus.CounterOpts{Name: "trackcore_ws_dropped_total", Help: "WebSocket messages dropped for slow clients"}),
		Notifications: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_notifications_total", Help: "Notification deliveries"}, []string{"channel", "status"}),
		Commands:      prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_commands_total", Help: "Command lifecycle transitions"}, []string{"state"}),
		Forwarded:     prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_forwarded_total", Help: "Forwarding deliveries"}, []string{"type", "status"}),
		JobRuns:       prometheus.NewCounterVec(prometheus.CounterOpts{Name: "trackcore_job_runs_total", Help: "Scheduled job runs"}, []string{"job", "status"}),
	}
	r.MustRegister(m.HTTPRequests, m.HTTPDuration, m.GatewayConns, m.GatewayFrames, m.GatewayErrors, m.GatewayBytes,
		m.Positions, m.IngestLatency, m.EventsCreated, m.WSClients, m.WSDropped, m.Notifications, m.Commands, m.Forwarded, m.JobRuns)
	return m
}

// ObserveHTTP is an httpx.Observer.
func (m *Metrics) ObserveHTTP(method, route string, status int, d time.Duration) {
	m.HTTPRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.HTTPDuration.WithLabelValues(method, route).Observe(d.Seconds())
}

// Handler serves the Prometheus text exposition.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{EnableOpenMetrics: false})
}

// GaugeFunc registers a gauge computed on scrape.
func (m *Metrics) GaugeFunc(name, help string, f func() float64) {
	m.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, f))
}
