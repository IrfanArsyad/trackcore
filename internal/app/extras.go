package app

import (
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/module"
	"trackcore/migrations"
)

type pgxTx = pgx.Tx

// optionalModules returns modules wired in optional files (compatibility,
// quality); see compat.go.
func (a *App) optionalModules() []module.Module {
	mods := append(a.extras, a.optionalWiring()...)
	for _, build := range optionalBuilders {
		mods = append(mods, build(a))
	}
	return mods
}

// optionalBuilders construct modules registered by optional wiring files
// (init in assistant.go).
var optionalBuilders []func(*App) module.Module

// afterHTTP runs hooks that need the native /api/v1 handler.
func (a *App) afterHTTP() {
	for _, f := range afterHTTPHooks {
		f(a)
	}
}

var afterHTTPHooks []func(*App)

// Native returns the in-process /api/v1 handler (for adapters).
func (a *App) Native() any { return a.native }

func latestMigration() (int64, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return 0, err
	}
	var vs []int64
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		num, _, _ := strings.Cut(name, "_")
		if v, err := strconv.ParseInt(num, 10, 64); err == nil {
			vs = append(vs, v)
		}
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i] < vs[j] })
	if len(vs) == 0 {
		return 0, nil
	}
	return vs[len(vs)-1], nil
}
