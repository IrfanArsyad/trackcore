package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"

	"trackcore/internal/core/contracts"
	"trackcore/internal/gateway/session"
	"trackcore/internal/protocol"
	"trackcore/internal/protocol/registry"
	"trackcore/protocols/osmand"
)

// OsmAnd pull delivery (upstream OsmAndProtocolDecoder readQueuedCommands(id, 1)):
// commands for a live HTTP session are queued and returned, one per
// accepted request, as the 200 response body.
func TestHTTPQueuedCommandDelivery(t *testing.T) {
	reg := registry.NewEmpty()
	reg.MustRegister(osmand.New())
	e := newEnv(t, nil, []Spec{{Protocol: osmand.ID, Host: "127.0.0.1"}}, func(d *Deps) { d.Registry = reg })
	id := e.dev.Ref("dev1").DeviceID
	custom := func(data string) protocol.Command {
		return protocol.Command{Type: protocol.CommandCustom, Attributes: map[string]any{protocol.CommandKeyData: data}}
	}
	if err := e.g.SendCommand(context.Background(), id, custom("x")); !errors.Is(err, contracts.ErrDeviceOffline) {
		t.Fatalf("no session yet: %v", err)
	}
	base := "http://" + e.addr(osmand.ID, protocol.HTTP)
	c := &http.Client{Timeout: ioTimeout}
	req := func(q string) (int, string) {
		resp, err := c.Get(base + "/?id=dev1&lat=1&lon=2&timestamp=1700000000" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if s, body := req(""); s != 200 || body != "" {
		t.Fatalf("first request %d %q", s, body)
	}
	if _, ok := e.g.Session(id); !ok {
		t.Fatal("http device not routable")
	}
	if err := e.g.SendCommand(context.Background(), id, custom("interval=30")); err != nil {
		t.Fatal(err)
	}
	if err := e.g.SendCommand(context.Background(), id, custom("interval=60")); err != nil {
		t.Fatal(err)
	}
	if err := e.g.SendCommand(context.Background(), id, protocol.Command{Type: protocol.CommandEngineStop}); !errors.Is(err, protocol.ErrUnsupportedCommand) {
		t.Fatalf("unsupported: %v", err)
	}
	// a failed (rejected) request does not consume a queued command
	e.ing.SetFail(errors.New("db down"))
	if s, body := req(""); s != 503 || body != "" {
		t.Fatalf("failed request %d %q", s, body)
	}
	e.ing.SetFail(nil)
	for _, want := range []string{"interval=30", "interval=60", ""} {
		if s, body := req(""); s != 200 || body != want {
			t.Fatalf("got %d %q want %q", s, body, want)
		}
	}
	// bounded queue
	for i := 0; i < session.MaxQueuedReplies; i++ {
		if err := e.g.SendCommand(context.Background(), id, custom(fmt.Sprint(i))); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.g.SendCommand(context.Background(), id, custom("overflow")); !errors.Is(err, session.ErrReplyQueueFull) {
		t.Fatalf("queue bound: %v", err)
	}
	packets := e.g.P.Capture.Recent(session.RecentFilter{Protocol: osmand.ID})
	found := false
	for _, p := range packets {
		if p.Direction == session.Out && p.Note == "queued command" && string(p.Data) == "interval=60" {
			found = true
		}
	}
	if !found {
		t.Fatal("delivered command not captured")
	}
}
