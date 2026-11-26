//go:build integration

// Package integration holds process-level release-gate tests (TC-31-006):
// the real trackcore binary is killed with SIGKILL while ingesting, then
// restarted and fed the same data again (devices retransmit unacknowledged
// messages). The database must contain each position exactly once, domain
// events must not duplicate, and the outbox must drain completely.
//
//	TRACKCORE_TEST_DATABASE_URL=... go test -tags integration ./tests/integration/
package integration

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/internal/testutil/pgtest"
)

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func buildBinary(t *testing.T) string {
	_, self, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(self), "..", "..")
	bin := filepath.Join(t.TempDir(), "trackcore")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/trackcore")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

type server struct {
	cmd  *exec.Cmd
	base string
}

func start(t *testing.T, bin, cfgPath, dsn, base string) *server {
	cmd := exec.Command(bin, "serve", "-config", cfgPath)
	cmd.Env = append(os.Environ(), "TRACKCORE_DATABASE_URL="+dsn)
	logf, _ := os.Create(filepath.Join(filepath.Dir(cfgPath), fmt.Sprintf("server-%d.log", time.Now().UnixNano())))
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if r, err := http.Get(base + "/readyz"); err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return &server{cmd: cmd, base: base}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	t.Fatal("server not ready")
	return nil
}

func TestCrashDuringIngestThenReplay(t *testing.T) {
	db := pgtest.New(t)
	bin := buildBinary(t)
	dir := t.TempDir()
	httpPort, osmPort := freePort(t), freePort(t)
	cfg := fmt.Sprintf(`server: {host: 127.0.0.1, port: %d, dataDir: %q}
database: {autoMigrate: true}
protocols: {osmand: {enabled: true, port: %d, host: 127.0.0.1}}
security: {secureCookies: false}
media: {path: %q}
backup: {path: %q}
logging: {level: info}
`, httpPort, dir, osmPort, filepath.Join(dir, "media"), filepath.Join(dir, "backups"))
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	tenant := db.Tenant(t, "crash")
	db.Exec(t, `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1, 'crash-dev', 'Crash test')`, tenant)

	base := fmt.Sprintf("http://127.0.0.1:%d", httpPort)
	osm := fmt.Sprintf("http://127.0.0.1:%d", osmPort)
	const n = 400
	t0 := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	send := func(i int) error {
		speed := "0"
		if (i/40)%2 == 1 { // alternate stopped/moving blocks → motion events
			speed = "30"
		}
		q := url.Values{"id": {"crash-dev"}, "lat": {fmt.Sprint(-6.3 + float64(i)*0.0005)}, "lon": {fmt.Sprint(106.65 + float64(i)*0.0005)},
			"timestamp": {fmt.Sprint(t0.Add(time.Duration(i) * 10 * time.Second).Unix())}, "speed": {speed}}
		c := http.Client{Timeout: 5 * time.Second}
		r, err := c.Post(osm+"/?"+q.Encode(), "text/plain", nil)
		if err != nil {
			return err
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("status %d", r.StatusCode)
		}
		return nil
	}

	s1 := start(t, bin, cfgPath, db.DSN, base)
	acked := 0
	for i := 0; i < n; i++ {
		if i == n/2 {
			_ = s1.cmd.Process.Signal(syscall.SIGKILL) // crash mid-stream: no graceful shutdown
			_, _ = s1.cmd.Process.Wait()
			break
		}
		if err := send(i); err == nil {
			acked++
		}
	}
	t.Logf("acknowledged before crash: %d", acked)

	s2 := start(t, bin, cfgPath, db.DSN, base)
	defer func() { _ = s2.cmd.Process.Signal(syscall.SIGTERM); _, _ = s2.cmd.Process.Wait() }()
	for i := 0; i < n; i++ { // device retransmits everything it is unsure about
		if err := send(i); err != nil {
			t.Fatalf("replay %d: %v", i, err)
		}
	}
	// wait for the outbox to drain
	ctx := context.Background()
	var pending, dead, positions, dupEvents, dupPositions int
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		_ = db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
			_ = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending','leased')), count(*) FILTER (WHERE status='dead') FROM outbox`).Scan(&pending, &dead)
			return nil
		})
		if pending == 0 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	_ = db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM positions`).Scan(&positions)
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT fix_time FROM positions GROUP BY device_id, fix_time HAVING count(*) > 1) d`).Scan(&dupPositions)
		_ = tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT type, event_time FROM events GROUP BY device_id, type, event_time HAVING count(*) > 1) d`).Scan(&dupEvents)
		return nil
	})
	if pending != 0 || dead != 0 {
		t.Errorf("outbox not drained after crash: pending=%d dead=%d", pending, dead)
	}
	if positions != n || dupPositions != 0 {
		t.Errorf("positions=%d (want %d) duplicates=%d", positions, n, dupPositions)
	}
	if dupEvents != 0 {
		t.Errorf("duplicate domain events after replay: %d", dupEvents)
	}
	var events int
	_ = db.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM events`).Scan(&events)
	})
	if events == 0 {
		t.Error("no domain events produced")
	}
	t.Logf("positions=%d events=%d", positions, events)
	_ = strings.TrimSpace
}
