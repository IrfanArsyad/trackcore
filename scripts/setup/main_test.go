package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"trackcore/internal/core/config"
)

func TestWizardCLIWritesFiles(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	err := run([]string{"-public-url", "https://track.example.com", "-protocols", "gt06:5023, osmand:5055", "-behind-proxy", "-out", dir}, nil, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	cfg, err := config.Load(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Protocols["gt06"].Enabled || cfg.Protocols["osmand"].Port != 5055 || len(cfg.Server.TrustedProxies) == 0 {
		t.Fatalf("config %+v", cfg.Protocols)
	}
	env, _ := os.ReadFile(filepath.Join(dir, ".env"))
	if !strings.Contains(string(env), "TRACKCORE_SETUP_TOKEN=") {
		t.Fatal(".env missing setup token")
	}
	if strings.Contains(out.String(), "TRACKCORE_SETUP_TOKEN=") {
		t.Fatal("secret printed to stdout")
	}
	// second run refuses to overwrite
	if err := run([]string{"-public-url", "https://track.example.com", "-out", dir}, nil, &out); err == nil {
		t.Fatal("overwrite without -force")
	}
	if err := run([]string{"-public-url", "https://track.example.com", "-out", dir, "-force"}, nil, &out); err != nil {
		t.Fatal(err)
	}
}

func TestWizardCLIExtraProtocolPorts(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := run([]string{"-public-url", "https://x.org", "-protocols", "gt06:5023,h02:5013", "-out", dir}, nil, &out); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "compose.override.yaml"))
	if err != nil || !strings.Contains(string(b), `"5013:5013/tcp"`) || !strings.Contains(string(b), `"5013:5013/udp"`) ||
		strings.Contains(string(b), "5023") {
		t.Fatalf("override %v: %s", err, b)
	}
	for _, name := range []string{"nosuch", "watch"} { // unknown and candidate-only protocols
		if err := run([]string{"-public-url", "https://x.org", "-protocols", name + ":5093", "-out", t.TempDir()}, nil, &out); err == nil {
			t.Fatalf("unsupported protocol %s accepted", name)
		}
	}
}

func TestWizardCLIInteractiveAndErrors(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	in := strings.NewReader("http://192.168.1.10:8082\nteltonika:5027\nn\n")
	if err := run([]string{"-i", "-out", dir}, in, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	cfg, err := config.Load(filepath.Join(dir, "config.yaml"))
	if err != nil || cfg.Security.SecureCookies || !cfg.Protocols["teltonika"].Enabled {
		t.Fatalf("interactive config: %v %+v", err, cfg.Security)
	}
	for _, args := range [][]string{
		{"-out", t.TempDir()}, // no public URL
		{"-public-url", "https://x.org", "-protocols", "gt06", "-out", t.TempDir()},          // missing port
		{"-public-url", "https://x.org", "-protocols", "gt06:abc", "-out", t.TempDir()},      // bad port
		{"-public-url", "https://x.org", "-protocols", "gt06:1,gt06:2", "-out", t.TempDir()}, // duplicate
		{"-public-url", "https://x.org", "-protocols", "gt06:8082", "-out", t.TempDir()},     // port clash
		{"-bogus"},
	} {
		if err := run(args, strings.NewReader(""), &out); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
