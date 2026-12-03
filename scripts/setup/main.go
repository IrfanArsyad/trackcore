// Command setup is the secure configuration wizard (TC-30-003). It writes
// config.yaml (no secrets, references environment variables) and a 0600
// .env with freshly generated database passwords, the one-time setup token
// and the backup passphrase, ready for `docker compose up`.
//
//	go run ./scripts/setup -public-url https://track.example.com \
//	    -protocols gt06:5023,teltonika:5027,osmand:5055 -behind-proxy -out .
//
// With -i the wizard asks for missing answers on the terminal. It never
// overwrites existing files unless -force is given.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"trackcore/internal/modules/operations"
	"trackcore/internal/protocol"
	"trackcore/protocols/all"
)

// transports looks up the transports of every protocol, so a typo or a
// protocol without an adapter fails here and not when the server starts.
func transports(protos map[string]int) (map[string][]string, error) {
	reg, err := all.NewRegistry()
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for name := range protos {
		m, ok := reg.Manifest(name)
		if !ok || m.Status == protocol.StatusCandidate {
			return nil, fmt.Errorf("protocol %q is not supported (see docs/manual/lampiran-a-protokol.md)", name)
		}
		for _, t := range m.Transports {
			out[name] = append(out[name], string(t))
		}
	}
	return out, nil
}

func parseProtocols(s string) (map[string]int, error) {
	out := map[string]int{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, port, ok := strings.Cut(part, ":")
		if !ok {
			return nil, fmt.Errorf("protocol %q: expected name:port", part)
		}
		p, err := strconv.Atoi(port)
		if err != nil {
			return nil, fmt.Errorf("protocol %q: invalid port", part)
		}
		if _, dup := out[name]; dup {
			return nil, fmt.Errorf("protocol %q listed twice", name)
		}
		out[strings.ToLower(strings.TrimSpace(name))] = p
	}
	return out, nil
}

func ask(r *bufio.Reader, w io.Writer, question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(w, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(w, "%s: ", question)
	}
	line, err := r.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return def, nil
	}
	return line, nil
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(stdout)
	publicURL := fs.String("public-url", "", "external URL, e.g. https://track.example.com")
	port := fs.Int("http-port", 8082, "published host web/API port (TRACKCORE_HTTP_PORT; the container always listens on 8082)")
	protocols := fs.String("protocols", "gt06:5023,teltonika:5027,osmand:5055", "enabled device protocols name:port,...")
	proxy := fs.Bool("behind-proxy", false, "TLS terminates at a reverse proxy (trust private proxy ranges)")
	lang := fs.String("language", "en", "default notification language (en|id)")
	out := fs.String("out", ".", "output directory for config.yaml and .env")
	force := fs.Bool("force", false, "overwrite existing files")
	interactive := fs.Bool("i", false, "ask for missing answers interactively")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *interactive {
		r := bufio.NewReader(stdin)
		var err error
		if *publicURL, err = ask(r, stdout, "Public URL", *publicURL); err != nil {
			return err
		}
		if *protocols, err = ask(r, stdout, "Device protocols (name:port,...)", *protocols); err != nil {
			return err
		}
		answer, err := ask(r, stdout, "Behind a TLS reverse proxy? (y/n)", map[bool]string{true: "y", false: "n"}[*proxy])
		if err != nil {
			return err
		}
		*proxy = strings.HasPrefix(strings.ToLower(answer), "y")
	}
	protos, err := parseProtocols(*protocols)
	if err != nil {
		return err
	}
	trans, err := transports(protos)
	if err != nil {
		return err
	}
	res, err := operations.Generate(operations.WizardInput{PublicURL: *publicURL, HTTPPort: *port, BehindProxy: *proxy,
		Protocols: protos, Transports: trans, Language: *lang}, nil)
	if err != nil {
		return err
	}
	cfgPath, envPath, err := operations.WriteFiles(*out, res, *force)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s and %s (mode 0600; keep it secret, never commit it)\n", cfgPath, envPath)
	if res.Override != nil {
		fmt.Fprintln(stdout, "wrote compose.override.yaml: publishes the extra device ports (open them in the firewall too)")
	}
	fmt.Fprintln(stdout, "next steps:")
	fmt.Fprintln(stdout, "  1. docker compose up -d")
	fmt.Fprintln(stdout, "  2. open the public URL and create the first administrator with the setup token")
	fmt.Fprintln(stdout, "     (TRACKCORE_SETUP_TOKEN in .env) — see docs/runbooks/setup-wizard.md")
	fmt.Fprintln(stdout, "  3. store TRACKCORE_BACKUP_PASSPHRASE offline: backups cannot be restored without it")
	return nil
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "setup:", err)
		os.Exit(1)
	}
}
