// Command seed creates a local development dataset (TC-00-006): a demo
// tenant with its first administrator, nested device groups, six demo
// devices and synthetic positions around Tangerang Selatan, Indonesia.
//
// It talks to a running TrackCore exactly like a client would (native API
// for accounts/groups/devices, GT06 over TCP for positions), so it never
// writes another module's tables and exercises the real ingest pipeline.
// All data is synthetic. It is idempotent: existing groups and devices are
// reused; positions are appended.
//
//	TRACKCORE_SEED_ADMIN_PASSWORD=... TRACKCORE_SETUP_TOKEN=... \
//	  go run ./scripts/seed -server http://127.0.0.1:8082 -gt06 127.0.0.1:5023
//
// Flags -csv writes the generated positions to stdout instead of sending.
package main

import (
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strconv"
	"time"
)

type options struct {
	server, gt06, email, name, tenant, password, setupToken string
	hours                                                   int
	seed                                                    uint64
	pace                                                    time.Duration
	positions, csvOut                                       bool
}

func parseFlags(args []string, getenv func(string) string) (options, error) {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	var o options
	fs.StringVar(&o.server, "server", envOr(getenv, "TRACKCORE_SEED_SERVER", "http://127.0.0.1:8082"), "TrackCore base URL")
	fs.StringVar(&o.gt06, "gt06", envOr(getenv, "TRACKCORE_SEED_GT06", "127.0.0.1:5023"), "GT06 listener host:port for synthetic positions")
	fs.StringVar(&o.email, "email", envOr(getenv, "TRACKCORE_SEED_ADMIN_EMAIL", "admin@demo.trackcore.local"), "administrator e-mail")
	fs.StringVar(&o.name, "name", "Demo Administrator", "administrator name")
	fs.StringVar(&o.tenant, "tenant", "Demo Fleet Tangerang Selatan", "tenant name (used on first setup)")
	fs.IntVar(&o.hours, "hours", 24, "hours of history per device")
	var seed uint
	fs.UintVar(&seed, "seed", 20261126, "random seed (deterministic tracks)")
	fs.DurationVar(&o.pace, "pace", 2*time.Millisecond, "delay between GT06 frames")
	fs.BoolVar(&o.positions, "positions", true, "send synthetic positions")
	fs.BoolVar(&o.csvOut, "csv", false, "print generated positions as CSV and exit (no server needed)")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	o.seed = uint64(seed)
	o.password = getenv("TRACKCORE_SEED_ADMIN_PASSWORD")
	o.setupToken = getenv("TRACKCORE_SETUP_TOKEN")
	if o.hours < 1 || o.hours > 24*31 {
		return o, errors.New("-hours must be 1..744")
	}
	if !o.csvOut && len(o.password) < 10 {
		return o, errors.New("set TRACKCORE_SEED_ADMIN_PASSWORD (at least 10 characters); passwords are never taken from flags")
	}
	return o, nil
}

func envOr(getenv func(string) string, k, def string) string {
	if v := getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	o, err := parseFlags(os.Args[1:], os.Getenv)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if o.csvOut {
		if err := writeCSV(os.Stdout, o, time.Now().UTC()); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := run(ctx, o, time.Now().UTC(), log.New(os.Stderr, "seed: ", 0)); err != nil {
		log.Fatal(err)
	}
}

func genOptions(o options, now time.Time) GenOptions {
	return GenOptions{Seed: o.seed, End: now, Duration: time.Duration(o.hours) * time.Hour}
}

func writeCSV(w io.Writer, o options, now time.Time) error {
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"uniqueId", "time", "latitude", "longitude", "speedKmh", "course", "ignition"})
	for i, d := range Devices {
		for _, p := range Track(d, i, genOptions(o, now)) {
			_ = cw.Write([]string{d.UniqueID, p.Time.Format(time.RFC3339), strconv.FormatFloat(p.Lat, 'f', 6, 64),
				strconv.FormatFloat(p.Lon, 'f', 6, 64), strconv.FormatFloat(p.SpeedKmh, 'f', 0, 64),
				strconv.FormatFloat(p.Course, 'f', 0, 64), strconv.FormatBool(p.Ignition)})
		}
	}
	cw.Flush()
	return cw.Error()
}

func run(ctx context.Context, o options, now time.Time, lg *log.Logger) error {
	c, err := NewClient(o.server, 30*time.Second)
	if err != nil {
		return err
	}
	need, err := c.SetupRequired(ctx)
	if err != nil {
		return fmt.Errorf("server info: %w", err)
	}
	if need {
		if o.setupToken == "" {
			return errors.New("server needs first-time setup: set TRACKCORE_SETUP_TOKEN (see <dataDir>/setup-token)")
		}
		if err := c.Setup(ctx, o.setupToken, o.email, o.name, o.password, o.tenant); err != nil {
			return fmt.Errorf("setup: %w", err)
		}
		lg.Printf("created tenant %q and administrator %s", o.tenant, o.email)
	}
	if err := c.Login(ctx, o.email, o.password); err != nil {
		return fmt.Errorf("login as %s: %w", o.email, err)
	}
	groupIDs := map[string]string{}
	for _, g := range Groups {
		id, created, err := c.EnsureGroup(ctx, g.Name, groupIDs[g.Parent])
		if err != nil {
			return fmt.Errorf("group %s: %w", g.Name, err)
		}
		groupIDs[g.Name] = id
		if created {
			lg.Printf("group %s created", g.Name)
		}
	}
	for _, d := range Devices {
		_, created, err := c.EnsureDevice(ctx, d, groupIDs[d.Group])
		if err != nil {
			return fmt.Errorf("device %s: %w", d.UniqueID, err)
		}
		if created {
			lg.Printf("device %s (%s) created", d.Name, d.UniqueID)
		}
	}
	if !o.positions {
		return nil
	}
	total := 0
	for i, d := range Devices {
		pts := Track(d, i, genOptions(o, now))
		n, err := SendGT06(ctx, o.gt06, d.UniqueID, pts, o.pace)
		total += n
		if err != nil {
			return fmt.Errorf("positions for %s via GT06 %s (is protocols.gt06 enabled?): %w", d.UniqueID, o.gt06, err)
		}
		lg.Printf("sent %d synthetic positions for %s", n, d.Name)
	}
	lg.Printf("done: %d positions", total)
	return nil
}
