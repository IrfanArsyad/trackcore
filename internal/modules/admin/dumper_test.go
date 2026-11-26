package admin

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestExecDumperKeepsPasswordOffArgv runs stand-in client tools that print
// their argv and environment to prove the password only travels via PGPASSWORD.
func TestExecDumperKeepsPasswordOffArgv(t *testing.T) {
	dir := t.TempDir()
	dump := writeScript(t, dir, "pg_dump", "echo \"ARGS:$*\"\necho \"PW:$PGPASSWORD\"\n")
	d := ExecDumper{PgDump: dump, DSN: "postgres://owner:topsecret@db:5432/tc"}
	var out bytes.Buffer
	if err := d.Dump(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out.String(), "\n")
	if strings.Contains(lines[0], "topsecret") || !strings.Contains(lines[0], "--format=custom") || !strings.Contains(lines[0], "--dbname=postgres://owner@db:5432/tc") {
		t.Fatalf("argv: %q", lines[0])
	}
	if lines[1] != "PW:topsecret" {
		t.Fatalf("password not passed via env: %q", lines[1])
	}
	missing := ExecDumper{PgDump: filepath.Join(dir, "nope"), DSN: "host=x"}
	if err := missing.Dump(context.Background(), io.Discard); err == nil {
		t.Fatal("missing binary: want error")
	}
	failing := ExecDumper{PgDump: writeScript(t, dir, "pg_dump_fail", "echo \"auth failed for topsecret\" >&2\nexit 1\n"), DSN: d.DSN}
	err := failing.Dump(context.Background(), io.Discard)
	if err == nil || strings.Contains(err.Error(), "topsecret") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("dump error must be reported and redacted: %v", err)
	}
}

// TestExecDumperRestorePipeline checks the pg_restore → psql pipeline: the
// prelude and COMMIT wrap the rendered script, COMMIT is withheld when
// pg_restore fails, and psql failures surface.
func TestExecDumperRestorePipeline(t *testing.T) {
	dir := t.TempDir()
	got := filepath.Join(dir, "psql-input.sql")
	argv := filepath.Join(dir, "psql-argv")
	writeScript(t, dir, "psql", "echo \"$* PW=$PGPASSWORD\" > "+argv+"\ncat > "+got+"\n")
	ok := writeScript(t, dir, "pg_restore", "echo \"$*\" >&2\ncat\n")
	d := ExecDumper{PgRestore: ok, DSN: "postgres://owner:topsecret@db/tc"}
	if err := d.Restore(context.Background(), strings.NewReader("CREATE TABLE restored();\n")); err != nil {
		t.Fatal(err)
	}
	sql, _ := os.ReadFile(got)
	s := string(sql)
	if !strings.HasPrefix(s, `\set ON_ERROR_STOP on`+"\nBEGIN;") || !strings.Contains(s, "DROP TABLE IF EXISTS public.%I CASCADE") ||
		!strings.Contains(s, "CREATE TABLE restored();") || !strings.HasSuffix(s, "COMMIT;\n") {
		t.Fatalf("psql input:\n%s", s)
	}
	a, _ := os.ReadFile(argv)
	if strings.Contains(strings.SplitN(string(a), " PW=", 2)[0], "topsecret") || !strings.HasSuffix(strings.TrimSpace(string(a)), "PW=topsecret") ||
		!strings.Contains(string(a), "--set=ON_ERROR_STOP=1") {
		t.Fatalf("psql argv/env: %s", a)
	}

	// pg_restore fails after emitting part of the script: no COMMIT reaches psql
	bad := writeScript(t, dir, "pg_restore_bad", "echo \"CREATE TABLE half();\"\necho \"archive corrupt near topsecret\" >&2\nexit 1\n")
	d = ExecDumper{PgRestore: bad, PSQL: filepath.Join(dir, "psql"), DSN: d.DSN}
	err := d.Restore(context.Background(), strings.NewReader("x"))
	if err == nil || strings.Contains(err.Error(), "topsecret") || !strings.Contains(err.Error(), "database unchanged") {
		t.Fatalf("render failure: %v", err)
	}
	sql, _ = os.ReadFile(got)
	if strings.Contains(string(sql), "COMMIT;") || !strings.Contains(string(sql), "CREATE TABLE half();") {
		t.Fatalf("COMMIT sent after failed render:\n%s", sql)
	}

	// psql fails (e.g. ON_ERROR_STOP) → error
	failPSQL := writeScript(t, dir, "psql_fail", "cat > /dev/null\necho \"ERROR: permission denied\" >&2\nexit 3\n")
	d = ExecDumper{PgRestore: ok, PSQL: failPSQL, DSN: d.DSN}
	if err := d.Restore(context.Background(), strings.NewReader("SELECT 1;\n")); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("psql failure: %v", err)
	}
	if psqlFor("/usr/lib/postgresql/17/bin/pg_restore") != "/usr/lib/postgresql/17/bin/psql" || psqlFor("pg_restore") != "psql" {
		t.Fatal("psqlFor")
	}
}
