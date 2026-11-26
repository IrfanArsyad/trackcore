package operations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
	"trackcore/migrations"
)

// TestComposeDatabaseBootstrap (TC-30-002/005) starts the compose database
// image with deploy/postgres/initdb/10-trackcore.sh, then proves that
//   - the non-superuser owner role can apply every migration,
//   - the runtime role receives grants, cannot bypass RLS and cannot
//     create objects,
//   - pg_dump as the owner succeeds despite FORCE ROW LEVEL SECURITY.
//
// It needs Docker and is opt-in: TRACKCORE_TEST_DOCKER=1.
func TestComposeDatabaseBootstrap(t *testing.T) {
	if os.Getenv("TRACKCORE_TEST_DOCKER") == "" {
		t.Skip("TRACKCORE_TEST_DOCKER not set; skipping Docker-based compose database test")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available")
	}
	script, err := filepath.Abs(filepath.Join(appRoot, "deploy", "postgres", "initdb", "10-trackcore.sh"))
	if err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	name := "tc-ops-test-" + hex.EncodeToString(b[:])
	ownerPw, _ := RandomSecret(nil, 18)
	appPw, _ := RandomSecret(nil, 18)
	superPw, _ := RandomSecret(nil, 18)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	run := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if out, err := run("run", "-d", "--rm", "--name", name,
		"-e", "POSTGRES_USER=postgres", "-e", "POSTGRES_DB=postgres", "-e", "POSTGRES_PASSWORD="+superPw,
		"-e", "POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256",
		"-e", "TRACKCORE_DB_OWNER_PASSWORD="+ownerPw, "-e", "TRACKCORE_DB_APP_PASSWORD="+appPw,
		"-v", script+":/docker-entrypoint-initdb.d/20-trackcore.sh:ro",
		"-p", "127.0.0.1::5432", "postgis/postgis:17-3.5"); err != nil {
		t.Fatalf("docker run: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	port, err := run("port", name, "5432/tcp")
	if err != nil {
		t.Fatalf("docker port: %v %s", err, port)
	}
	hostPort := strings.TrimSpace(strings.Split(port, "\n")[0])
	ownerDSN := fmt.Sprintf("postgres://trackcore_owner:%s@%s/trackcore?sslmode=disable", ownerPw, hostPort)
	appDSN := fmt.Sprintf("postgres://trackcore_app:%s@%s/trackcore?sslmode=disable", appPw, hostPort)

	// wait for initdb + restart: the owner can only log in after the script ran
	deadline := time.Now().Add(2 * time.Minute)
	for {
		c, err := pgx.Connect(ctx, ownerDSN)
		if err == nil {
			_ = c.Close(ctx)
			break
		}
		if time.Now().After(deadline) {
			logs, _ := run("logs", name)
			t.Fatalf("database not ready: %v\n%s", err, logs)
		}
		time.Sleep(time.Second)
	}

	if _, err := database.Migrate(ctx, ownerDSN, migrations.FS, nil); err != nil {
		t.Fatalf("owner role cannot apply migrations: %v", err)
	}
	if err := database.GrantRuntimeRole(ctx, ownerDSN, "trackcore_app"); err != nil {
		t.Fatalf("grant runtime role: %v", err)
	}

	app, err := database.Open(ctx, appDSN, database.Options{MaxConns: 2}, nil)
	if err != nil {
		t.Fatalf("runtime role connect: %v", err)
	}
	defer app.Close()
	var super, bypass bool
	if err := app.Pool.QueryRow(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&super, &bypass); err != nil {
		t.Fatal(err)
	}
	if super || bypass {
		t.Fatalf("runtime role must not be superuser/bypass RLS: super=%v bypass=%v", super, bypass)
	}
	var tenant uuid.UUID
	if err := app.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO tenants (name) VALUES ('ops-test') RETURNING id`).Scan(&tenant)
	}); err != nil {
		t.Fatalf("runtime role DML: %v", err)
	}
	var n int
	if err := app.Pool.QueryRow(ctx, `SELECT count(*) FROM tenants`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS not enforced for runtime role without scope: n=%d err=%v", n, err)
	}
	if err := app.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM tenants`).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("tenant scope: n=%d err=%v", n, err)
	}
	if _, err := app.Pool.Exec(ctx, `CREATE TABLE intruder (id int)`); err == nil {
		t.Fatal("runtime role can create tables in public")
	}

	// backups run as the owner: pg_dump must not trip over FORCE RLS
	dump := exec.CommandContext(ctx, "docker", "exec", "-e", "PGPASSWORD="+ownerPw, name,
		"pg_dump", "-Fc", "-h", "127.0.0.1", "-U", "trackcore_owner", "-d", "trackcore")
	out, err := dump.Output()
	if err != nil {
		msg := ""
		if ee, ok := err.(*exec.ExitError); ok {
			msg = string(ee.Stderr)
		}
		t.Fatalf("pg_dump as owner: %v %s", err, msg)
	}
	if len(out) < 1024 || string(out[:5]) != "PGDMP" {
		t.Fatalf("unexpected dump (%d bytes)", len(out))
	}
}
