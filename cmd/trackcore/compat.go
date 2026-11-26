package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"strings"

	"trackcore/internal/app"
	"trackcore/internal/core/config"
	"trackcore/internal/modules/compatibility"
	"trackcore/migrations"
)

func init() {
	// trackcore convert-config [-out trackcore.yaml] [-report r.md] [-format md|json] [-strict] traccar.xml
	extraCommands["convert-config"] = func(ctx context.Context, args []string, stdout, _ io.Writer) error {
		return compatibility.ConvertConfigMain(ctx, args, stdout)
	}
	// trackcore import-traccar -config trackcore.yaml <plan|run|resume|reconcile|rollback|status> [flags]
	// Runs with the owner (migration) DSN (ADR-013) against an assembled, not
	// running, application; the server should be stopped or in maintenance.
	extraCommands["import-traccar"] = importTraccar
}

func importTraccar(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	path := os.Getenv("TRACKCORE_CONFIG")
	rest := args[:0:0]
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-config" || a == "--config":
			if i+1 >= len(args) {
				return errors.New("-config requires a value")
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(a, "-config="), strings.HasPrefix(a, "--config="):
			path = a[strings.Index(a, "=")+1:]
		default:
			rest = append(rest, a)
		}
	}
	_ = flag.CommandLine
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	// the importer needs owner credentials: run the whole app on the migrate DSN
	if cfg.Database.MigrateDSN.Value() != "" {
		cfg.Database.DSN = cfg.Database.MigrateDSN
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
	native, err := compatibility.NativeFromRegistry(a.Registry)
	if err != nil {
		return err
	}
	return compatibility.ImportMain(ctx, rest, stdout, compatibility.ImportDeps{
		DB: a.DB, Native: native, Devices: a.Devices.Service.Directory(),
		RetentionDays: cfg.Tracking.RetentionDays, Migrations: migrations.FS, Log: log,
	})
}
