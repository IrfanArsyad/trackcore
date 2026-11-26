package groupctest

// Standard per-adapter test suite for the group C ports (test-only helper).

import (
	"testing"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/protocoltest"
	"trackcore/internal/protocol/protocoltest/upstream"
	"trackcore/internal/protocol/registry"
)

// Suite bundles the standard checks for one adapter.
type Suite struct {
	New func() protocol.Adapter
	Kit Kit
	// Classes are the upstream test classes the fixtures come from.
	Classes []string
	// Port and Status are the expected manifest values.
	Port   int
	Status string
	// Terminate restores the stream form of an Unframed vector for the
	// stream parity check (nil = no stream parity check).
	Terminate func([]byte) []byte
}

// Run runs fixtures, upstream drift, framing invariants, stream parity and
// registry validation as subtests.
func (s Suite) Run(t *testing.T) {
	a := s.New()
	t.Run("Fixtures", func(t *testing.T) { s.Kit.Run(t, a) })
	t.Run("UpstreamInSync", func(t *testing.T) {
		for _, class := range s.Classes {
			t.Run(class, func(t *testing.T) {
				upstream.CheckInSync(t, upstream.Options{TestClass: class, Protocol: a.Manifest().ID}, s.Kit.Dir)
			})
		}
	})
	if a.Manifest().HasTransport(protocol.TCP) {
		t.Run("FramingInvariants", func(t *testing.T) {
			protocoltest.FramingInvariants(t, s.New(), s.Kit.ReviewedCopy(t))
		})
		if s.Terminate != nil {
			t.Run("StreamParity", func(t *testing.T) { StreamParity(t, s.New(), s.Kit, s.Terminate) })
		}
	}
	t.Run("Manifest", func(t *testing.T) {
		r := registry.New()
		if err := r.Register(s.New()); err != nil {
			t.Fatal(err)
		}
		m, ok := r.Manifest(a.Manifest().ID)
		status := s.Status
		if status == "" {
			status = protocol.StatusImplemented
		}
		if !ok || m.Status != status || m.DefaultPort != s.Port || m.UpstreamPort != s.Port {
			t.Fatalf("manifest %+v", m)
		}
		if got := r.SupportedCommands(m.ID); len(got) != len(a.Manifest().Commands) {
			t.Fatalf("commands %v", got)
		}
	})
}
