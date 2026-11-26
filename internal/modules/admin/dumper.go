package admin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Dumper produces and restores PostgreSQL custom-format archives. The
// default implementation runs pg_dump / pg_restore / psql; tests inject fakes.
type Dumper interface {
	// Dump writes a custom-format (-Fc) archive of the whole database to w.
	Dump(ctx context.Context, w io.Writer) error
	// Restore atomically replaces every non-extension object of schema public
	// with the contents of the custom-format archive read from r. On any
	// error the database is left unchanged.
	Restore(ctx context.Context, r io.Reader) error
}

// ExecDumper runs the PostgreSQL client tools. The password is never passed
// on the command line: it is removed from the DSN and supplied through the
// PGPASSWORD environment variable of the child processes only.
//
// Restore does not use `pg_restore --clean`: that fails on partitioned
// tables ("cannot drop inherited constraint") and cannot drop extension
// objects owned by another role. Instead pg_restore renders the archive as
// SQL (--file=-) which psql executes inside one transaction after a prelude
// that drops the existing non-extension objects of schema public; COMMIT is
// only sent when pg_restore exited successfully, and psql runs with
// ON_ERROR_STOP, so any failure rolls everything back.
type ExecDumper struct {
	PgDump    string // backup.pgDumpPath
	PgRestore string // backup.pgRestorePath
	PSQL      string // backup.psqlPath (default "psql"); empty = psql next to pg_restore
	DSN       string // owner DSN (database.migrateDsn)
}

const maxStderr = 64 << 10

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// psqlFor returns the psql binary that ships next to pgRestore.
func psqlFor(pgRestore string) string {
	if dir := filepath.Dir(pgRestore); pgRestore != "" && dir != "." {
		return filepath.Join(dir, "psql")
	}
	return "psql"
}

// Dump implements Dumper.
func (e ExecDumper) Dump(ctx context.Context, w io.Writer) error {
	dsn, pass, err := sanitizeDSN(e.DSN)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, orDefault(e.PgDump, "pg_dump"), "--format=custom", "--no-password", "--dbname="+dsn)
	return run(cmd, pass, nil, w)
}

// restorePrelude drops all objects of schema public that do not belong to an
// extension (PostGIS, pgcrypto stay installed) so the archive can be replayed.
const restorePrelude = `\set ON_ERROR_STOP on
BEGIN;
DO $tc_restore$
DECLARE r record;
BEGIN
  FOR r IN SELECT c.relname, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = 'public' AND c.relkind IN ('r','p','f','v','m','S')
      AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
      -- identity/serial sequences are dropped together with their table
      AND NOT (c.relkind = 'S' AND EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass
        AND d.objid = c.oid AND d.deptype IN ('i','a')))
  LOOP
    EXECUTE format(CASE r.relkind WHEN 'v' THEN 'DROP VIEW IF EXISTS public.%I CASCADE'
      WHEN 'm' THEN 'DROP MATERIALIZED VIEW IF EXISTS public.%I CASCADE'
      WHEN 'S' THEN 'DROP SEQUENCE IF EXISTS public.%I CASCADE'
      WHEN 'f' THEN 'DROP FOREIGN TABLE IF EXISTS public.%I CASCADE'
      ELSE 'DROP TABLE IF EXISTS public.%I CASCADE' END, r.relname);
  END LOOP;
  FOR r IN SELECT p.proname, pg_get_function_identity_arguments(p.oid) AS args FROM pg_proc p
    JOIN pg_namespace n ON n.oid = p.pronamespace
    WHERE n.nspname = 'public'
      AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_proc'::regclass AND d.objid = p.oid AND d.deptype = 'e')
  LOOP
    EXECUTE format('DROP ROUTINE IF EXISTS public.%I(%s) CASCADE', r.proname, r.args);
  END LOOP;
  FOR r IN SELECT t.typname, t.typtype FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
    WHERE n.nspname = 'public' AND t.typtype IN ('e','d','r','c')
      AND (t.typrelid = 0 OR (SELECT c.relkind FROM pg_class c WHERE c.oid = t.typrelid) = 'c')
      AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')
  LOOP
    EXECUTE format(CASE WHEN r.typtype = 'd' THEN 'DROP DOMAIN IF EXISTS public.%I CASCADE' ELSE 'DROP TYPE IF EXISTS public.%I CASCADE' END, r.typname);
  END LOOP;
END $tc_restore$;
`

// restoreScriptArgs render the archive as SQL without ownership, comments
// (COMMENT ON EXTENSION needs extension ownership) or replication objects.
func restoreScriptArgs() []string {
	return []string{"--no-owner", "--no-comments", "--no-publications", "--no-subscriptions", "--no-security-labels", "--file=-"}
}

// Restore implements Dumper.
func (e ExecDumper) Restore(ctx context.Context, r io.Reader) error {
	dsn, pass, err := sanitizeDSN(e.DSN)
	if err != nil {
		return err
	}
	pgRestore := orDefault(e.PgRestore, "pg_restore")
	psql := orDefault(e.PSQL, psqlFor(e.PgRestore))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	render := exec.CommandContext(ctx, pgRestore, restoreScriptArgs()...)
	render.Env = childEnv(pass)
	render.Stdin = r
	var renderErr limitedBuffer
	render.Stderr = &renderErr
	script, err := render.StdoutPipe()
	if err != nil {
		return err
	}
	if err := render.Start(); err != nil {
		return fmt.Errorf("%s: %w", pgRestore, err)
	}
	gate := &commitGate{script: script, wait: render.Wait}
	apply := exec.CommandContext(ctx, psql, "--no-psqlrc", "--quiet", "--no-password", "--set=ON_ERROR_STOP=1",
		"--dbname="+dsn, "--file=-")
	applyErr := run(apply, pass, io.MultiReader(strings.NewReader(restorePrelude), gate), io.Discard)
	if applyErr != nil {
		cancel() // stop pg_restore if psql gave up first
	}
	renderWaitErr := gate.finish()
	if renderWaitErr != nil {
		msg := redact(strings.TrimSpace(renderErr.String()), pass)
		return fmt.Errorf("%s: %w: %s (database unchanged)", pgRestore, renderWaitErr, msg)
	}
	if applyErr != nil {
		return fmt.Errorf("%w (database unchanged)", applyErr)
	}
	return nil
}

// commitGate streams the rendered script and appends COMMIT only after
// pg_restore exited successfully; otherwise psql hits EOF inside the open
// transaction, which PostgreSQL rolls back.
type commitGate struct {
	script  io.Reader
	wait    func() error
	once    sync.Once
	waitErr error
	tail    io.Reader
}

func (g *commitGate) finish() error {
	g.once.Do(func() {
		_, _ = io.Copy(io.Discard, g.script)
		g.waitErr = g.wait()
	})
	return g.waitErr
}

func (g *commitGate) Read(p []byte) (int, error) {
	if g.tail != nil {
		return g.tail.Read(p)
	}
	n, err := g.script.Read(p)
	if err == io.EOF {
		if g.finish() != nil {
			return n, io.EOF
		}
		g.tail = strings.NewReader("COMMIT;\n")
		if n > 0 {
			return n, nil
		}
		return g.tail.Read(p)
	}
	return n, err
}

func childEnv(password string) []string {
	return append(os.Environ(), "PGPASSWORD="+password, "PGCONNECT_TIMEOUT=15")
}

func redact(msg, password string) string {
	if password != "" {
		msg = strings.ReplaceAll(msg, password, "[REDACTED]")
	}
	return msg
}

func run(cmd *exec.Cmd, password string, stdin io.Reader, stdout io.Writer) error {
	cmd.Env = childEnv(password)
	var stderr limitedBuffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := redact(strings.TrimSpace(stderr.String()), password)
		if msg != "" {
			return fmt.Errorf("%s: %w: %s", cmd.Path, err, msg)
		}
		return fmt.Errorf("%s: %w", cmd.Path, err)
	}
	return nil
}

type limitedBuffer struct {
	mu sync.Mutex
	bytes.Buffer
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if room := maxStderr - l.Len(); room > 0 {
		if len(p) > room {
			l.Buffer.Write(p[:room])
		} else {
			l.Buffer.Write(p)
		}
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Buffer.String()
}

var kvPassword = regexp.MustCompile(`(?i)(^|\s)password\s*=\s*('(?:[^'\\]|\\.)*'|\S+)\s*`)

// sanitizeDSN removes the password from a URL or key=value DSN and returns it separately.
func sanitizeDSN(dsn string) (clean, password string, err error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return "", "", errors.New("backup: database DSN not configured")
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, perr := url.Parse(dsn)
		if perr != nil {
			return "", "", errors.New("backup: invalid database DSN")
		}
		if u.User != nil {
			password, _ = u.User.Password()
			u.User = url.User(u.User.Username())
		}
		q := u.Query()
		if p := q.Get("password"); p != "" {
			password = p
			q.Del("password")
			u.RawQuery = q.Encode()
		}
		return u.String(), password, nil
	}
	if m := kvPassword.FindStringSubmatch(dsn); m != nil {
		password = strings.Trim(m[2], "'")
		password = strings.ReplaceAll(password, `\'`, "'")
		dsn = strings.TrimSpace(kvPassword.ReplaceAllString(dsn, "$1"))
	}
	return dsn, password, nil
}
