package simulator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"sort"
	"sync"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/all"
)

// Target is one protocol endpoint of the gateway under test.
type Target struct {
	Protocol  string
	Transport protocol.Transport
	Addr      string  // host:port
	Weight    float64 // share of devices (relative)
}

// Config is a simulation run.
type Config struct {
	Targets  []Target
	Devices  int
	Interval time.Duration
	// Duration bounds the run (0 = until the context ends).
	Duration time.Duration
	// Ramp is the connect rate in devices per second (0 = all at once).
	Ramp      float64
	Route     *Route
	Behaviour Behaviour
	// OfflineBuffer bounds samples kept per device while disconnected
	// (0 = drop); Batch is the flush batch size after reconnect.
	OfflineBuffer int
	Batch         int
	// StormAt drops every connection at this offset and reconnects all
	// devices simultaneously (0 = no storm).
	StormAt time.Duration
	// Malformed is the per-sample probability of an extra malformed frame.
	Malformed   float64
	Fragment    bool
	FragmentMax int
	IDPrefix    string
	IDStart     int64
	// Heartbeat sends a keep-alive every N samples (0 = never).
	Heartbeat   int
	AckTimeout  time.Duration
	DialTimeout time.Duration
	Seed        int64
	// Report prints a progress report every interval (0 = final only).
	Report     time.Duration
	ReportJSON bool
	Out        io.Writer
}

// Validate checks and defaults the configuration.
func (c *Config) Validate() error {
	var p []string
	if len(c.Targets) == 0 {
		p = append(p, "at least one target protocol required")
	}
	for _, t := range c.Targets {
		if t.Weight < 0 || math.IsNaN(t.Weight) {
			p = append(p, fmt.Sprintf("%s: weight must be >= 0", t.Protocol))
		}
		if _, _, err := net.SplitHostPort(t.Addr); err != nil {
			p = append(p, fmt.Sprintf("%s: invalid address %q", t.Protocol, t.Addr))
		}
		switch t.Transport {
		case protocol.TCP, protocol.UDP, protocol.HTTP:
		default:
			p = append(p, fmt.Sprintf("%s: invalid transport %q", t.Protocol, t.Transport))
		}
	}
	if c.Devices < 1 || c.Devices > 1_000_000 {
		p = append(p, "devices must be 1..1000000")
	}
	if c.Interval < 10*time.Millisecond {
		p = append(p, "interval must be >= 10ms")
	}
	if c.Duration < 0 || c.StormAt < 0 || c.Ramp < 0 {
		p = append(p, "duration, reconnect-storm and ramp must be >= 0")
	}
	if c.Malformed < 0 || c.Malformed > 1 {
		p = append(p, "malformed must be within 0..1")
	}
	if c.OfflineBuffer < 0 || c.OfflineBuffer > 100000 {
		p = append(p, "offline-buffer must be 0..100000")
	}
	b := c.Behaviour
	if b.SpeedMinKph < 0 || b.SpeedMaxKph < b.SpeedMinKph || b.SpeedMaxKph > 400 {
		p = append(p, "speed range must satisfy 0 <= min <= max <= 400 km/h")
	}
	for name, v := range map[string]float64{"stop-prob": b.StopProb, "sensor-prob": b.SensorProb, "alarm-prob": b.AlarmProb} {
		if v < 0 || v > 1 {
			p = append(p, name+" must be within 0..1")
		}
	}
	if _, err := IMEI(c.IDPrefix, c.IDStart+int64(c.Devices)); err != nil || c.IDStart < 0 {
		p = append(p, "id-prefix/id-start do not leave room for all devices")
	}
	if len(p) > 0 {
		sort.Strings(p)
		return fmt.Errorf("simulator: invalid configuration: %v", p)
	}
	if c.Route == nil {
		c.Route = SyntheticLoop(TangerangSelatan, 3000, 48)
	}
	if c.Batch <= 0 {
		c.Batch = 10
	}
	if c.FragmentMax <= 0 {
		c.FragmentMax = 8
	}
	if c.AckTimeout <= 0 {
		c.AckTimeout = 10 * time.Second
	}
	if c.DialTimeout <= 0 {
		c.DialTimeout = 5 * time.Second
	}
	if c.Out == nil {
		c.Out = io.Discard
	}
	return nil
}

// Builders maps protocol IDs to traffic builders.
type Builders struct {
	Stream map[string]protocol.SimBuilder
	HTTP   map[string]protocol.SimHTTPBuilder
}

// BuildersFromRegistry collects builders from implemented adapters.
func BuildersFromRegistry(r *registry.Registry) Builders {
	b := Builders{Stream: map[string]protocol.SimBuilder{}, HTTP: map[string]protocol.SimHTTPBuilder{}}
	for _, m := range r.Implemented() {
		if a, ok := r.Adapter(m.ID); ok {
			if sb, ok := a.(protocol.SimBuilder); ok {
				b.Stream[m.ID] = sb
			}
		}
		if a, ok := r.HTTPAdapter(m.ID); ok {
			if hb, ok := a.(protocol.SimHTTPBuilder); ok {
				b.HTTP[m.ID] = hb
			}
		}
	}
	return b
}

// DefaultBuilders uses every implemented adapter of protocols/all.
func DefaultBuilders() Builders {
	b := Builders{Stream: map[string]protocol.SimBuilder{}, HTTP: map[string]protocol.SimHTTPBuilder{}}
	for _, a := range all.Adapters() {
		if sb, ok := a.(protocol.SimBuilder); ok {
			b.Stream[sb.Manifest().ID] = sb
		}
		if hb, ok := a.(protocol.SimHTTPBuilder); ok {
			b.HTTP[hb.Manifest().ID] = hb
		}
	}
	return b
}

// Runner executes a simulation.
type Runner struct {
	cfg     Config
	b       Builders
	m       *Metrics
	storm   chan struct{}
	client  *http.Client
	tr      *http.Transport
	devices []*device
}

// NewRunner validates cfg and prepares the virtual devices.
func NewRunner(cfg Config, b Builders) (*Runner, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	tr := &http.Transport{MaxIdleConns: cfg.Devices, MaxIdleConnsPerHost: cfg.Devices, IdleConnTimeout: 90 * time.Second,
		DialContext: (&net.Dialer{Timeout: cfg.DialTimeout}).DialContext, ResponseHeaderTimeout: cfg.AckTimeout}
	r := &Runner{cfg: cfg, b: b, m: NewMetrics(time.Now()), storm: make(chan struct{}), tr: tr,
		client: &http.Client{Transport: tr, Timeout: cfg.AckTimeout}}
	var weights float64
	for _, t := range cfg.Targets {
		weights += t.Weight
	}
	if weights == 0 {
		return nil, errors.New("simulator: target weights sum to zero")
	}
	for _, t := range cfg.Targets {
		if t.Transport == protocol.HTTP {
			if _, ok := b.HTTP[t.Protocol]; !ok {
				return nil, fmt.Errorf("simulator: no HTTP traffic builder for %s", t.Protocol)
			}
		} else if sb, ok := b.Stream[t.Protocol]; !ok {
			return nil, fmt.Errorf("simulator: no stream traffic builder for %s", t.Protocol)
		} else if !sb.Manifest().HasTransport(t.Transport) {
			return nil, fmt.Errorf("simulator: %s does not support %s", t.Protocol, t.Transport)
		}
	}
	length := cfg.Route.Length()
	for i := 0; i < cfg.Devices; i++ {
		t := pickTarget(cfg.Targets, weights, i)
		uid, err := IMEI(cfg.IDPrefix, cfg.IDStart+int64(i))
		if err != nil {
			return nil, err
		}
		seed := cfg.Seed + int64(i)*7919
		d := &device{r: r, idx: i, uid: uid, target: t, rng: rand.New(rand.NewSource(seed)),
			veh: NewVehicle(cfg.Behaviour, cfg.Route, float64(i)*length/float64(cfg.Devices), seed),
			pc:  r.m.Protocol(t.Protocol)}
		if t.Transport == protocol.HTTP {
			d.http = b.HTTP[t.Protocol]
		} else {
			d.stream = b.Stream[t.Protocol]
		}
		r.devices = append(r.devices, d)
	}
	return r, nil
}

// pickTarget distributes devices over targets by weight with a low
// discrepancy (golden ratio) sequence so protocols interleave during ramp-up.
func pickTarget(ts []Target, total float64, i int) Target {
	x := math.Mod(float64(i)*0.6180339887498949+0.5, 1) * total
	acc := 0.0
	for _, t := range ts {
		acc += t.Weight
		if x < acc {
			return t
		}
	}
	return ts[len(ts)-1]
}

// UniqueIDs returns the device identifiers (to pre-register devices).
func (r *Runner) UniqueIDs() []string {
	out := make([]string, len(r.devices))
	for i, d := range r.devices {
		out[i] = d.uid
	}
	return out
}

// Metrics returns live metrics.
func (r *Runner) Metrics() *Metrics { return r.m }

// Run drives all devices until Duration elapses or ctx ends and returns the
// final report. All goroutines and connections are released on return.
func (r *Runner) Run(ctx context.Context) (Report, error) {
	if r.cfg.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.cfg.Duration)
		defer cancel()
	}
	var aux sync.WaitGroup
	stopAux := make(chan struct{})
	if r.cfg.StormAt > 0 {
		aux.Add(1)
		go func() {
			defer aux.Done()
			t := time.NewTimer(r.cfg.StormAt)
			defer t.Stop()
			select {
			case <-t.C:
				r.tr.CloseIdleConnections()
				close(r.storm)
			case <-ctx.Done():
			case <-stopAux:
			}
		}()
	}
	if r.cfg.Report > 0 {
		aux.Add(1)
		go func() {
			defer aux.Done()
			t := time.NewTicker(r.cfg.Report)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					r.write(r.m.Snapshot(time.Now(), len(r.devices)))
				case <-ctx.Done():
					return
				case <-stopAux:
					return
				}
			}
		}()
	}
	var wg sync.WaitGroup
	var gap time.Duration
	if r.cfg.Ramp > 0 {
		gap = time.Duration(float64(time.Second) / r.cfg.Ramp)
	}
start:
	for _, d := range r.devices {
		wg.Add(1)
		go func(d *device) {
			defer wg.Done()
			d.run(ctx)
		}(d)
		if gap > 0 {
			select {
			case <-ctx.Done():
				break start
			case <-time.After(gap):
			}
		}
	}
	wg.Wait()
	close(stopAux)
	aux.Wait()
	r.tr.CloseIdleConnections()
	rep := r.m.Snapshot(time.Now(), len(r.devices))
	r.write(rep)
	return rep, nil
}

func (r *Runner) write(rep Report) {
	if r.cfg.ReportJSON {
		_ = rep.WriteJSON(r.cfg.Out)
	} else {
		_ = rep.WriteText(r.cfg.Out)
	}
}
