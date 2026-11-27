// Command wslatency measures device-to-UI latency (docs/06): it logs in like
// the web UI, subscribes to /ws/v1/tracking and, for every live position in a
// delta, records receive time − fixTime. Run it on the simulator host (same
// clock). Positions whose fixTime has whole-second precision (GT06, OsmAnd)
// carry up to 1 s of truncation; the report separates millisecond-precision
// samples (Teltonika) which give the exact figure.
//
//	go run ./tests/load/wslatency -server http://127.0.0.1:8082 -email … -password … -duration 5m
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type delta struct {
	Type      string `json:"type"`
	Positions []struct {
		DeviceID string    `json:"deviceId"`
		FixTime  time.Time `json:"fixTime"`
	} `json:"positions"`
}

func pct(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	i := int(float64(len(v)-1) * p)
	return v[i]
}

func main() {
	server := flag.String("server", "http://127.0.0.1:8082", "TrackCore base URL")
	email := flag.String("email", "", "login e-mail")
	password := flag.String("password", os.Getenv("TRACKCORE_PASSWORD"), "password (or TRACKCORE_PASSWORD)")
	duration := flag.Duration("duration", 5*time.Minute, "measurement duration")
	flag.Parse()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	body := fmt.Sprintf(`{"email":%q,"password":%q}`, *email, *password)
	resp, err := c.Post(*server+"/api/v1/session", "application/json", strings.NewReader(body))
	if err != nil || resp.StatusCode != 200 {
		fmt.Fprintln(os.Stderr, "login failed:", err, resp)
		os.Exit(1)
	}
	resp.Body.Close()
	u, _ := url.Parse(*server)
	hdr := http.Header{"Origin": {*server}}
	for _, ck := range jar.Cookies(u) {
		hdr.Add("Cookie", ck.Name+"="+ck.Value)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, strings.Replace(*server, "http", "ws", 1)+"/ws/v1/tracking", &websocket.DialOptions{HTTPHeader: hdr})
	if err != nil {
		fmt.Fprintln(os.Stderr, "ws:", err)
		os.Exit(1)
	}
	conn.SetReadLimit(64 << 20)
	var all, precise []float64
	deltas, resyncs := 0, 0
	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			break
		}
		now := time.Now()
		var d delta
		if json.Unmarshal(b, &d) != nil {
			continue
		}
		switch d.Type {
		case "delta":
			deltas++
		case "resync-required":
			// behave like the web UI: request a fresh snapshot and keep measuring
			resyncs++
			_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resync"}`))
			continue
		default:
			continue
		}
		for _, p := range d.Positions {
			if p.FixTime.IsZero() {
				continue
			}
			ms := float64(now.Sub(p.FixTime).Microseconds()) / 1000
			all = append(all, ms)
			if p.FixTime.Nanosecond() != 0 {
				precise = append(precise, ms)
			}
		}
	}
	sort.Float64s(all)
	sort.Float64s(precise)
	out := map[string]any{"deltas": deltas, "resyncs": resyncs, "samples": len(all), "preciseSamples": len(precise),
		"allMs":     map[string]float64{"p50": pct(all, .5), "p95": pct(all, .95), "p99": pct(all, .99), "max": pct(all, 1)},
		"preciseMs": map[string]float64{"p50": pct(precise, .5), "p95": pct(precise, .95), "p99": pct(precise, .99), "max": pct(precise, 1)}}
	_ = json.NewEncoder(os.Stdout).Encode(out)
}
