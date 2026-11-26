package simulator

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
)

// Main implements `trackcore simulate [flags]`. It returns when the run
// completes (-duration) or ctx is canceled, after printing the final report.
func Main(ctx context.Context, args []string, stdout io.Writer) error {
	return run(ctx, args, stdout, DefaultBuilders())
}

func run(ctx context.Context, args []string, stdout io.Writer, b Builders) error {
	cfg, err := ParseFlags(args, stdout, b)
	if err != nil {
		return err
	}
	r, err := NewRunner(cfg, b)
	if err != nil {
		return err
	}
	_, err = r.Run(ctx)
	return err
}

// ParseFlags converts CLI arguments to a Config.
func ParseFlags(args []string, stdout io.Writer, b Builders) (Config, error) {
	fs := flag.NewFlagSet("simulate", flag.ContinueOnError)
	fs.SetOutput(stdout)
	def := DefaultBehaviour()
	target := fs.String("target", "127.0.0.1", "gateway host")
	protos := fs.String("protocols", "gt06:5023=1,teltonika:5027=1,osmand:5055=1",
		"comma-separated protocol[:port][/transport][=weight] list")
	transports := fs.String("transport", "", "transport overrides, e.g. teltonika=udp")
	devices := fs.Int("devices", 10, "number of virtual devices")
	interval := fs.Duration("interval", 30*time.Second, "position interval per device")
	duration := fs.Duration("duration", 0, "run time (0 = until interrupted)")
	ramp := fs.Float64("ramp", 50, "connect rate in devices per second (0 = all at once)")
	routeFile := fs.String("route", "", "route file (GeoJSON LineString/FeatureCollection or CSV lat,lon); default: synthetic loop around Tangerang Selatan")
	speed := fs.String("speed", fmt.Sprintf("%g-%g", def.SpeedMinKph, def.SpeedMaxKph), "cruising speed range in km/h (min-max)")
	stopProb := fs.Float64("stop-prob", def.StopProb, "per-sample probability of an ignition-off stop")
	stopSamples := fs.Int("stop-samples", def.StopSamples, "samples a stop lasts")
	sensorProb := fs.Float64("sensor-prob", def.SensorProb, "probability a sample carries sensors")
	alarmProb := fs.Float64("alarm-prob", def.AlarmProb, "per-sample alarm probability")
	offline := fs.Int("offline-buffer", 1000, "samples buffered per device while disconnected (0 = drop)")
	batch := fs.Int("batch", 10, "samples per message when flushing the offline buffer")
	storm := fs.Duration("reconnect-storm", 0, "drop and simultaneously reconnect all devices at this offset (0 = off)")
	malformed := fs.Float64("malformed", 0, "per-sample probability of an extra malformed frame")
	fragment := fs.Bool("fragment", false, "split TCP writes into random small chunks")
	fragmentMax := fs.Int("fragment-max", 8, "maximum fragment size in bytes")
	idPrefix := fs.String("id-prefix", "35", "IMEI prefix digits")
	idStart := fs.Int64("id-start", 1, "first device number")
	heartbeat := fs.Int("heartbeat", 4, "send a heartbeat every N samples (0 = never)")
	ackTimeout := fs.Duration("ack-timeout", 10*time.Second, "ACK / request timeout")
	dialTimeout := fs.Duration("dial-timeout", 5*time.Second, "connect timeout")
	seed := fs.Int64("seed", 1, "random seed (deterministic runs)")
	report := fs.Duration("report", 10*time.Second, "progress report interval (0 = final only)")
	jsonOut := fs.Bool("json", false, "JSON report lines")
	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("simulate: unexpected arguments %v", fs.Args())
	}
	lo, hi, err := parseRange(*speed)
	if err != nil {
		return Config{}, err
	}
	over, err := parseOverrides(*transports)
	if err != nil {
		return Config{}, err
	}
	targets, err := ParseTargets(*target, *protos, over, b)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{Targets: targets, Devices: *devices, Interval: *interval, Duration: *duration, Ramp: *ramp,
		Behaviour: Behaviour{SpeedMinKph: lo, SpeedMaxKph: hi, StopProb: *stopProb, StopSamples: *stopSamples,
			SensorProb: *sensorProb, AlarmProb: *alarmProb},
		OfflineBuffer: *offline, Batch: *batch, StormAt: *storm, Malformed: *malformed, Fragment: *fragment,
		FragmentMax: *fragmentMax, IDPrefix: *idPrefix, IDStart: *idStart, Heartbeat: *heartbeat,
		AckTimeout: *ackTimeout, DialTimeout: *dialTimeout, Seed: *seed, Report: *report, ReportJSON: *jsonOut, Out: stdout}
	if *routeFile != "" {
		if cfg.Route, err = LoadRoute(*routeFile); err != nil {
			return Config{}, err
		}
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseRange(s string) (float64, float64, error) {
	parts := strings.SplitN(s, "-", 2)
	lo, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil {
		return 0, 0, fmt.Errorf("simulate: invalid -speed %q", s)
	}
	hi := lo
	if len(parts) == 2 {
		if hi, err = strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err != nil {
			return 0, 0, fmt.Errorf("simulate: invalid -speed %q", s)
		}
	}
	if lo < 0 || hi < lo {
		return 0, 0, fmt.Errorf("simulate: -speed must be min-max with 0 <= min <= max")
	}
	return lo, hi, nil
}

func parseOverrides(s string) (map[string]protocol.Transport, error) {
	out := map[string]protocol.Transport{}
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		k, v, ok := strings.Cut(item, "=")
		if !ok || k == "" || v == "" {
			return nil, fmt.Errorf("simulate: invalid -transport item %q (want protocol=tcp|udp|http)", item)
		}
		out[strings.TrimSpace(k)] = protocol.Transport(strings.ToLower(strings.TrimSpace(v)))
	}
	return out, nil
}

// ParseTargets parses "protocol[:port][/transport][=weight]" items.
func ParseTargets(host, spec string, overrides map[string]protocol.Transport, b Builders) ([]Target, error) {
	if host == "" {
		return nil, errors.New("simulate: -target required")
	}
	var out []Target
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		weight := 1.0
		if k, w, ok := strings.Cut(item, "="); ok {
			v, err := strconv.ParseFloat(w, 64)
			if err != nil || v < 0 {
				return nil, fmt.Errorf("simulate: invalid weight in %q", item)
			}
			item, weight = k, v
		}
		var tr protocol.Transport
		if k, t, ok := strings.Cut(item, "/"); ok {
			item, tr = k, protocol.Transport(strings.ToLower(t))
		}
		name, portStr, hasPort := strings.Cut(item, ":")
		var m protocol.Manifest
		if sb, ok := b.Stream[name]; ok {
			m = sb.Manifest()
		} else if hb, ok := b.HTTP[name]; ok {
			m = hb.Manifest()
		} else {
			return nil, fmt.Errorf("simulate: no traffic builder for protocol %q", name)
		}
		port := m.DefaultPort
		if hasPort {
			p, err := strconv.Atoi(portStr)
			if err != nil || p < 1 || p > 65535 {
				return nil, fmt.Errorf("simulate: invalid port in %q", item)
			}
			port = p
		}
		if o, ok := overrides[name]; ok {
			tr = o
		}
		if tr == "" && len(m.Transports) > 0 {
			tr = m.Transports[0]
		}
		if !m.HasTransport(tr) {
			return nil, fmt.Errorf("simulate: %s does not support transport %q", name, tr)
		}
		if tr == protocol.HTTP {
			if _, ok := b.HTTP[name]; !ok {
				return nil, fmt.Errorf("simulate: %s has no HTTP builder", name)
			}
		}
		out = append(out, Target{Protocol: name, Transport: tr, Addr: net.JoinHostPort(host, strconv.Itoa(port)), Weight: weight})
	}
	if len(out) == 0 {
		return nil, errors.New("simulate: -protocols is empty")
	}
	return out, nil
}
