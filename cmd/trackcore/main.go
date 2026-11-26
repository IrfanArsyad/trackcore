// Command trackcore is the single TrackCore executable (ADR-001): HTTP API,
// WebSocket, embedded web UI, device listeners, workers and maintenance
// subcommands.
//
//	trackcore serve           -config config.yaml   run the server
//	trackcore migrate         -config config.yaml   apply database migrations and exit
//	trackcore config-check    -config config.yaml   validate and print the redacted configuration
//	trackcore bootstrap-admin -config config.yaml -email … -name … -tenant …   (password from TRACKCORE_ADMIN_PASSWORD or stdin)
//	trackcore simulate        [simulator flags]     virtual devices / load generator
//	trackcore convert-config  [flags]               translate upstream traccar.xml (compatibility)
//	trackcore import-traccar  -config … [flags]     import a pinned upstream database (compatibility)
//	trackcore version
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"gopkg.in/yaml.v3"

	"trackcore/internal/app"
	"trackcore/internal/core/config"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/modules/operations"
	"trackcore/internal/modules/simulator"
)

// Set via -ldflags "-X main.version=… -X main.commit=… -X main.date=…".
var (
	version = "dev"
	commit  = "unknown"
	date    = "unknown"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "trackcore:", err)
		os.Exit(1)
	}
}

func build() foundation.Build { return foundation.Build{Version: version, Commit: commit, Date: date} }

func run(args []string, stdout, stderr io.Writer) error {
	cmd := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "serve":
		return serve(ctx, args, stderr)
	case "migrate":
		return migrate(ctx, args, stderr)
	case "config-check":
		return configCheck(args, stdout)
	case "bootstrap-admin":
		return bootstrapAdmin(ctx, args, stdout, stderr)
	case "simulate":
		return simulator.Main(ctx, args, stdout)
	case "openapi":
		return openapi(ctx, args, stdout, stderr)
	case "version":
		fmt.Fprintf(stdout, "trackcore %s (commit %s, built %s)\n", version, commit, date)
		return nil
	case "help", "-h", "--help":
		fmt.Fprintln(stdout, usage)
		return nil
	default:
		if h, ok := extraCommands[cmd]; ok {
			return h(ctx, args, stdout, stderr)
		}
		return fmt.Errorf("unknown command %q\n%s", cmd, usage)
	}
}

const usage = `usage: trackcore <command> [flags]
commands: serve, migrate, config-check, bootstrap-admin, simulate, openapi, convert-config, import-traccar, version`

// extraCommands are registered by optional files (compatibility).
var extraCommands = map[string]func(ctx context.Context, args []string, stdout, stderr io.Writer) error{}

func loadConfig(name string, args []string) (config.Config, *flag.FlagSet, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	path := fs.String("config", os.Getenv("TRACKCORE_CONFIG"), "path to config YAML (optional; defaults + environment otherwise)")
	if err := fs.Parse(args); err != nil {
		return config.Config{}, fs, err
	}
	cfg, err := config.Load(*path)
	return cfg, fs, err
}

func logger(cfg config.Config, w io.Writer) (*slog.Logger, error) {
	log, err := operations.NewLogger(cfg.Logging, w, version)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(log)
	return log, nil
}

func serve(ctx context.Context, args []string, stderr io.Writer) error {
	cfg, _, err := loadConfig("serve", args)
	if err != nil {
		return err
	}
	log, err := logger(cfg, stderr)
	if err != nil {
		return err
	}
	log.Info("configuration loaded", "config", cfg.Redacted().Server)
	a, err := app.Open(ctx, cfg, log, build())
	if err != nil {
		return err
	}
	return a.Run(ctx)
}

func migrate(ctx context.Context, args []string, stderr io.Writer) error {
	cfg, _, err := loadConfig("migrate", args)
	if err != nil {
		return err
	}
	log, err := logger(cfg, stderr)
	if err != nil {
		return err
	}
	return app.Migrate(ctx, cfg, log)
}

func configCheck(args []string, stdout io.Writer) error {
	cfg, _, err := loadConfig("config-check", args)
	if err != nil {
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			for _, p := range ve.Problems {
				fmt.Fprintln(stdout, "invalid:", p)
			}
		}
		return err
	}
	b, err := yaml.Marshal(cfg.Redacted())
	if err != nil {
		return err
	}
	_, _ = stdout.Write(b)
	fmt.Fprintln(stdout, "# configuration valid")
	return nil
}

// openapi prints the native API description generated from mounted routes.
func openapi(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cfg, _, err := loadConfig("openapi", args)
	if err != nil {
		return err
	}
	log, err := logger(cfg, stderr)
	if err != nil {
		return err
	}
	a, err := app.Open(ctx, cfg, log, build())
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := a.OpenAPI()
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(b, '\n'))
	return err
}

func bootstrapAdmin(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bootstrap-admin", flag.ContinueOnError)
	path := fs.String("config", os.Getenv("TRACKCORE_CONFIG"), "config YAML")
	email := fs.String("email", "", "administrator e-mail (required)")
	name := fs.String("name", "Administrator", "display name")
	tenant := fs.String("tenant", "Default", "tenant name")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" {
		return errors.New("-email is required")
	}
	password := os.Getenv("TRACKCORE_ADMIN_PASSWORD")
	if password == "" {
		fmt.Fprint(stderr, "password: ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("password required (stdin or TRACKCORE_ADMIN_PASSWORD)")
		}
		password = strings.TrimRight(line, "\r\n")
	}
	cfg, err := config.Load(*path)
	if err != nil {
		return err
	}
	log, err := logger(cfg, stderr)
	if err != nil {
		return err
	}
	a, err := app.Open(ctx, cfg, log, build())
	if err != nil {
		return err
	}
	defer a.Close()
	if err := a.Identity.Service.BootstrapAdmin(ctx, *email, *name, password, *tenant); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "administrator created:", *email)
	return nil
}
