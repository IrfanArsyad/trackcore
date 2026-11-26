package upstream

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

// EnvUpstreamDir names the environment variable pointing at the pinned
// upstream checkout used by drift checks.
const EnvUpstreamDir = "TRACKCORE_UPSTREAM_DIR"

// Render extracts and renders fixtures: file name → JSON bytes.
func Render(o Options) (map[string][]byte, []Warning, error) {
	files, warns, err := Extract(o)
	if err != nil {
		return nil, nil, err
	}
	out := map[string][]byte{}
	for _, f := range files {
		b, err := protocoltest.Encode(f)
		if err != nil {
			return nil, nil, err
		}
		out[FileName(o.TestClass, f.Provenance.Method)] = b
	}
	return out, warns, nil
}

// Write renders fixtures into dir (creating it).
func Write(o Options, dir string) ([]string, []Warning, error) {
	rendered, warns, err := Render(o)
	if err != nil {
		return nil, nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	var names []string
	for name, b := range rendered {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return nil, nil, err
		}
		names = append(names, name)
	}
	return names, warns, nil
}

// Diff compares committed fixtures in dir with a fresh extraction and
// returns the names of missing or stale files.
func Diff(o Options, dir string) ([]string, error) {
	rendered, _, err := Render(o)
	if err != nil {
		return nil, err
	}
	var drift []string
	for name, want := range rendered {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			drift = append(drift, name+" (missing)")
			continue
		}
		if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			drift = append(drift, name+" (stale)")
		}
	}
	return drift, nil
}

// CheckInSync fails t when committed upstream fixtures drift from the
// pinned upstream test source. It is skipped unless TRACKCORE_UPSTREAM_DIR
// points at the pinned checkout.
func CheckInSync(t testing.TB, o Options, dir string) {
	t.Helper()
	root := os.Getenv(EnvUpstreamDir)
	if root == "" {
		t.Skip(EnvUpstreamDir + " not set; skipping upstream drift check")
	}
	o.Root = root
	drift, err := Diff(o, dir)
	if err != nil {
		t.Fatalf("extract %s: %v", o.TestClass, err)
	}
	if len(drift) > 0 {
		t.Fatalf("upstream fixtures out of date for %s: %v (regenerate with %s)", o.TestClass, drift, regenCommand(o, dir))
	}
}

func regenCommand(o Options, dir string) string {
	return fmt.Sprintf("go run ./internal/protocol/protocoltest/cmd/upstreamfixtures -upstream $%s -class %s -protocol %s -out %s",
		EnvUpstreamDir, o.TestClass, o.Protocol, dir)
}
