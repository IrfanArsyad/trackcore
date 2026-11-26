package framing

import (
	"bytes"
	"errors"
	"testing"

	"trackcore/internal/protocol"
)

func TestLengthField(t *testing.T) {
	spec := LengthSpec{Offset: 2, Size: 1, Adjust: 4, Max: 64} // GT06 0x7878 short frame shape
	frame := []byte{0x78, 0x78, 0x05, 0x13, 1, 2, 3, 4, 0xaa, 0xbb, 0x0d, 0x0a}
	n, err := LengthField(frame, spec)
	if err != nil || n != len(frame) {
		t.Fatalf("n=%d err=%v", n, err)
	}
	for i := 0; i < len(frame); i++ {
		if _, err := LengthField(frame[:i], spec); !errors.Is(err, protocol.ErrNeedMore) {
			t.Fatalf("prefix %d: %v", i, err)
		}
	}
	coalesced := append(append([]byte(nil), frame...), frame...)
	if n, _ := LengthField(coalesced, spec); n != len(frame) {
		t.Fatal("coalesced")
	}
	// declared length above max is rejected before the body arrives
	if _, err := LengthField([]byte{0, 0, 0xff}, LengthSpec{Offset: 2, Size: 1, Max: 100}); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	// 4-byte little-endian huge length rejected without allocation
	if _, err := LengthField([]byte{0xff, 0xff, 0xff, 0x7f}, LengthSpec{Size: 4, LittleEndian: true, Max: 1 << 20}); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatalf("le too large: %v", err)
	}
	// below minimum
	if _, err := LengthField([]byte{0x00, 0x00}, LengthSpec{Size: 2, Min: 4, Max: 10}); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatalf("min: %v", err)
	}
	if _, err := LengthField(frame, LengthSpec{}); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatal("invalid spec")
	}
	// LE 2-byte
	if n, err := LengthField([]byte{0x02, 0x00, 1, 2}, LengthSpec{Size: 2, LittleEndian: true, Max: 10}); err != nil || n != 4 {
		t.Fatalf("le: %d %v", n, err)
	}
}

func TestDelimited(t *testing.T) {
	n, err := Delimited([]byte("abc\r\ndef"), []byte("\r\n"), 16)
	if err != nil || n != 5 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if _, err := Delimited([]byte("abc"), []byte("\r\n"), 16); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal("need more")
	}
	if _, err := Delimited(bytes.Repeat([]byte("x"), 20), []byte("\n"), 16); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatal("too large without delimiter")
	}
	if _, err := Delimited(append(bytes.Repeat([]byte("x"), 20), '\n'), []byte("\n"), 16); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatal("too large with late delimiter")
	}
	n, err = DelimitedAny([]byte("ab#cd\n"), [][]byte{[]byte("\n"), []byte("#")}, 16)
	if err != nil || n != 3 {
		t.Fatalf("earliest delimiter: %d %v", n, err)
	}
	if _, err := DelimitedAny([]byte("x"), nil, 1); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatal("no delimiters")
	}
}

func TestFixedAndMarked(t *testing.T) {
	if n, err := Fixed([]byte{1, 2, 3}, 2); err != nil || n != 2 {
		t.Fatal("fixed")
	}
	if _, err := Fixed([]byte{1}, 2); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal("fixed need more")
	}
	if _, err := Fixed(nil, 0); err == nil {
		t.Fatal("fixed invalid")
	}
	n, err := Marked([]byte{0x7e, 1, 2, 0x7e, 9}, 0x7e, 0x7e, 16)
	if err != nil || n != 4 {
		t.Fatalf("marked %d %v", n, err)
	}
	var se *protocol.SkipError
	if _, err := Marked([]byte{1, 2, 0x7e, 3}, 0x7e, 0x7e, 16); !errors.As(err, &se) || se.N != 2 {
		t.Fatalf("skip: %v", err)
	}
	if _, err := Marked([]byte{1, 2}, 0x7e, 0x7e, 16); !errors.As(err, &se) || se.N != 2 {
		t.Fatal("skip all")
	}
	if _, err := Marked([]byte{0x7e, 1}, 0x7e, 0x7e, 16); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal("marked need more")
	}
	if _, err := Marked(append([]byte{0x7e}, make([]byte, 40)...), 0x7e, 0x7e, 16); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatal("marked too large")
	}
	if _, err := Marked(nil, 0x7e, 0x7e, 16); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal("empty")
	}
}

func TestEscape(t *testing.T) {
	table := map[byte]byte{0x01: 0x7d, 0x02: 0x7e} // JT808: 7d01 -> 7d, 7d02 -> 7e
	raw := []byte{0x30, 0x7e, 0x08, 0x7d, 0x55}
	esc, err := Escape(raw, 0x7d, table, 64)
	if err != nil || !bytes.Equal(esc, []byte{0x30, 0x7d, 0x02, 0x08, 0x7d, 0x01, 0x55}) {
		t.Fatalf("escape %x %v", esc, err)
	}
	back, err := Unescape(esc, 0x7d, table)
	if err != nil || !bytes.Equal(back, raw) {
		t.Fatalf("unescape %x %v", back, err)
	}
	if _, err := Unescape([]byte{0x7d}, 0x7d, table); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatal("trailing escape")
	}
	if _, err := Unescape([]byte{0x7d, 0x09}, 0x7d, table); !errors.Is(err, protocol.ErrInvalidFrame) {
		t.Fatal("unknown escape")
	}
	if _, err := Escape(bytes.Repeat([]byte{0x7e}, 10), 0x7d, table, 8); !errors.Is(err, protocol.ErrFrameTooLarge) {
		t.Fatal("escape bound")
	}
}

type fakeAdapter struct {
	n   int
	err error
	max int
	pan bool
}

func (f fakeAdapter) Manifest() protocol.Manifest {
	return protocol.Manifest{ID: "fake", MaxFrame: f.max}
}
func (f fakeAdapter) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if f.pan {
		panic("boom")
	}
	return f.n, f.err
}
func (fakeAdapter) Decode([]byte, *protocol.Session) (*protocol.Result, error) { return nil, nil }
func (fakeAdapter) Encode(protocol.Command, *protocol.Session) ([]byte, error) { return nil, nil }

func TestNext(t *testing.T) {
	buf := make([]byte, 10)
	cases := []struct {
		name string
		a    fakeAdapter
		max  int
		n    int
		skip int
		err  error
	}{
		{"ok", fakeAdapter{n: 4}, 100, 4, 0, nil},
		{"skip", fakeAdapter{err: protocol.Skip(3)}, 100, 0, 3, nil},
		{"bad skip", fakeAdapter{err: protocol.Skip(30)}, 100, 0, 0, protocol.ErrInvalidFrame},
		{"need more", fakeAdapter{err: protocol.ErrNeedMore}, 100, 0, 0, protocol.ErrNeedMore},
		{"need more at bound", fakeAdapter{err: protocol.ErrNeedMore}, 10, 0, 0, protocol.ErrFrameTooLarge},
		{"manifest bound", fakeAdapter{err: protocol.ErrNeedMore, max: 5}, 100, 0, 0, protocol.ErrFrameTooLarge},
		{"zero length", fakeAdapter{n: 0}, 100, 0, 0, protocol.ErrInvalidFrame},
		{"beyond buffer", fakeAdapter{n: 11}, 100, 0, 0, protocol.ErrInvalidFrame},
		{"above max", fakeAdapter{n: 8}, 6, 0, 0, protocol.ErrFrameTooLarge},
		{"invalid", fakeAdapter{err: protocol.ErrInvalidFrame}, 100, 0, 0, protocol.ErrInvalidFrame},
		{"panic", fakeAdapter{pan: true}, 100, 0, 0, protocol.ErrInvalidFrame},
	}
	for _, c := range cases {
		n, skip, err := Next(c.a, buf, nil, c.max)
		if n != c.n || skip != c.skip || (c.err == nil) != (err == nil) || (c.err != nil && !errors.Is(err, c.err)) {
			t.Errorf("%s: n=%d skip=%d err=%v", c.name, n, skip, err)
		}
	}
	if _, _, err := Next(fakeAdapter{n: 1}, nil, nil, 10); !errors.Is(err, protocol.ErrNeedMore) {
		t.Fatal("empty buffer")
	}
}

type lenPrefixed struct{}

func (lenPrefixed) Manifest() protocol.Manifest { return protocol.Manifest{ID: "lp", MaxFrame: 32} }
func (lenPrefixed) Frame(buf []byte, _ *protocol.Session) (int, error) {
	if buf[0] == 0 {
		return 0, protocol.Skip(1)
	}
	return LengthField(buf, LengthSpec{Size: 1, Max: 32})
}
func (lenPrefixed) Decode([]byte, *protocol.Session) (*protocol.Result, error) { return nil, nil }
func (lenPrefixed) Encode(protocol.Command, *protocol.Session) ([]byte, error) { return nil, nil }

func TestSplit(t *testing.T) {
	data := []byte{0, 2, 'a', 'b', 0, 0, 1, 'c', 3, 'x'}
	frames, consumed, err := Split(lenPrefixed{}, data, nil, 0)
	if !errors.Is(err, protocol.ErrNeedMore) || consumed != 8 || len(frames) != 2 || string(frames[1]) != "\x01c" {
		t.Fatalf("frames=%q consumed=%d err=%v", frames, consumed, err)
	}
}
