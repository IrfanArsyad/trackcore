// Package groupbtest holds fixture helpers shared by the group B protocol
// tests. Upstream decoder tests feed text protocols the payload without the
// frame delimiter that the upstream frame decoder strips; these helpers
// rewrite such fixtures so they can be run both as upstream feeds them
// (Decode only) and as the gateway feeds them (delimiter appended, Frame
// parity and fragmentation invariants checked).
package groupbtest

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"trackcore/internal/protocol/protocoltest"
)

// StepFunc rewrites one step of a fixture in place.
type StepFunc func(f *protocoltest.File, st *protocoltest.Step)

// Rewrite loads every fixture under dir, applies fn to every step and writes
// the result to a temporary directory, which it returns.
func Rewrite(t testing.TB, dir string, fn StepFunc) string {
	t.Helper()
	files, err := protocoltest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	for _, f := range files {
		for i := range f.Steps {
			fn(f, &f.Steps[i])
		}
		b, err := protocoltest.Encode(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, filepath.Base(f.Path())), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func isDecode(st *protocoltest.Step) bool {
	return (st.Mode == "" || st.Mode == "decode") && st.Command == nil && st.HTTP == nil
}

func frameChecked(f *protocoltest.File, st *protocoltest.Step) bool {
	if st.FrameCheck != nil {
		return *st.FrameCheck
	}
	return f.FrameCheck
}

// NoFrameCheck disables the Frame(input)==len(input) assertion of decode
// steps in upstream-test fixtures (vectors without their frame delimiter).
func NoFrameCheck(f *protocoltest.File, st *protocoltest.Step) {
	if f.Provenance.Kind == protocoltest.KindUpstreamTest && isDecode(st) && frameChecked(f, st) {
		off := false
		st.FrameCheck = &off
	}
}

// AppendDelimiter returns a StepFunc that appends delim to every
// frame-checked decode step of upstream-test fixtures whose input does not
// already end with it, keeping the frame check enabled; skip may veto
// individual steps (return true to leave the step unframed and unchecked).
func AppendDelimiter(delim string, skip func(f *protocoltest.File, st *protocoltest.Step) bool) StepFunc {
	return func(f *protocoltest.File, st *protocoltest.Step) {
		if f.Provenance.Kind != protocoltest.KindUpstreamTest || !isDecode(st) || !frameChecked(f, st) {
			return
		}
		if skip != nil && skip(f, st) {
			off := false
			st.FrameCheck = &off
			return
		}
		if st.Text != "" {
			if !hasSuffix(st.Text, delim) {
				st.Text += delim
			}
			return
		}
		if st.Input != "" {
			b, err := hex.DecodeString(st.Input)
			if err != nil {
				return
			}
			if !hasSuffix(string(b), delim) {
				st.Input = hex.EncodeToString(append(b, delim...))
			}
		}
	}
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

// Chain applies several StepFuncs in order.
func Chain(fns ...StepFunc) StepFunc {
	return func(f *protocoltest.File, st *protocoltest.Step) {
		for _, fn := range fns {
			fn(f, st)
		}
	}
}
