package binary

import (
	"errors"
	"math"
	"testing"

	"trackcore/internal/protocol"
)

func TestReaderIntegers(t *testing.T) {
	r := NewReader(MustHex("01 0203 0403 050607 080706 090a0b0c 0d0c0b0a 0102030405060708 0807060504030201 ff fffe ff8000"))
	if r.U8() != 1 || r.U16() != 0x0203 || r.U16LE() != 0x0304 || r.U24() != 0x050607 || r.U24LE() != 0x060708 {
		t.Fatal("u8/u16/u24")
	}
	if r.U32() != 0x090a0b0c || r.U32LE() != 0x0a0b0c0d {
		t.Fatal("u32")
	}
	if r.U64() != 0x0102030405060708 || r.U64LE() != 0x0102030405060708 {
		t.Fatal("u64")
	}
	if r.I8() != -1 || r.I16() != -2 || r.I24() != -32768 {
		t.Fatal("signed")
	}
	if r.Remaining() != 0 || r.Err() != nil {
		t.Fatalf("remaining %d err %v", r.Remaining(), r.Err())
	}
}

func TestReaderUnderflowNeverPanics(t *testing.T) {
	r := NewReader([]byte{1, 2, 3})
	if r.U32() != 0 {
		t.Fatal("expected zero value")
	}
	if !errors.Is(r.Err(), protocol.ErrInvalidFrame) || !errors.Is(r.Err(), ErrUnderflow) {
		t.Fatalf("err %v", r.Err())
	}
	if r.Remaining() != 0 {
		t.Fatal("underflow must move to end so loops terminate")
	}
	// every accessor is safe after underflow
	_ = r.U8()
	_ = r.U64LE()
	_ = r.Read(5)
	_ = r.Copy(-1)
	_ = r.Hex(3)
	_ = r.ASCII(2)
	_ = r.BCD(4)
	_ = r.BCDCoordinate()
	_ = r.Sub(10).U8()
	r.Skip(1)
	r.Seek(99)
	_ = r.GetU8(-1)
	_ = r.GetU16(2)
	_ = r.GetU32(100)
	_ = r.UN(9)
	if r.Err() != ErrUnderflow {
		t.Fatal("first error must stick")
	}
}

func TestReaderFloatsAndUN(t *testing.T) {
	w := NewWriter(64)
	w.F32(1.5)
	w.F64(-2.25)
	w.U32LE(math.Float32bits(3.5))
	w.Write([]byte{0x01, 0x02, 0x03})
	r := NewReader(w.Bytes())
	if r.F32() != 1.5 || r.F64() != -2.25 || r.F32LE() != 3.5 || r.UN(3) != 0x010203 {
		t.Fatal("floats/UN")
	}
}

func TestSubAndSeek(t *testing.T) {
	r := NewReader([]byte{1, 2, 3, 4, 5})
	r.Skip(1)
	s := r.Sub(3)
	if s.Len() != 3 || s.U8() != 2 || r.U8() != 5 {
		t.Fatal("sub")
	}
	r.Seek(0)
	if r.PeekU8() != 1 || r.PeekU16() != 0x0102 || r.Offset() != 0 {
		t.Fatal("peek")
	}
	if r.IndexOf(4) != 3 || r.IndexOf(9) != -1 || r.IndexOfIn(0, 2, 4) != -1 || r.IndexOfSeq([]byte{3, 4}) != 2 {
		t.Fatal("indexOf")
	}
	if string(r.Rest()) != string([]byte{1, 2, 3, 4, 5}) {
		t.Fatal("rest")
	}
}

func TestBCD(t *testing.T) {
	// IMEI 0864717003283581 as BCD (Gt06 login, upstream test line 17)
	r := NewReader(MustHex("0864717003283581"))
	if got := r.BCD(16); got != 864717003283581 {
		t.Fatalf("bcd %d", got)
	}
	// odd digit count peeks at the next high nibble without consuming it
	r = NewReader([]byte{0x12, 0x34, 0x56})
	if got := r.BCD(5); got != 12345 || r.Offset() != 2 {
		t.Fatalf("odd bcd %d off %d", got, r.Offset())
	}
	if r.BCD(25); r.Err() == nil {
		t.Fatal("too many digits must fail")
	}
}

func TestBCDCoordinate(t *testing.T) {
	// 0x02 0x23 0x45 0x67 -> 22 deg + (3*10+4 + (5*100+6*10+7)/1000)/60 = 22 + 34.567/60
	r := NewReader([]byte{0x02, 0x23, 0x45, 0x67})
	want := 22 + 34.567/60
	if got := r.BCDCoordinate(); math.Abs(got-want) > 1e-9 {
		t.Fatalf("coord %v want %v", got, want)
	}
	r = NewReader([]byte{0x82, 0x23, 0x45, 0x67})
	if got := r.BCDCoordinate(); math.Abs(got+want) > 1e-9 {
		t.Fatalf("negative coord %v", got)
	}
}

func TestTextHelpers(t *testing.T) {
	r := NewReader([]byte{'A', 0x80, 'B', 0xe9, ',', 'x', 12, 34})
	if s := r.ASCII(2); s != "A�" {
		t.Fatalf("ascii %q", s)
	}
	if s := r.Latin1(2); s != "Bé" {
		t.Fatalf("latin1 %q", s)
	}
	if s := string(r.Until(',')); s != "" || r.PeekU8() != 'x' {
		t.Fatalf("until %q", s)
	}
	r.Skip(1)
	if !(!r.Printable(2)) {
		t.Fatal("printable must reject control bytes")
	}
	if d := r.DecimalDigits(2); d != "1234" {
		t.Fatalf("digits %s", d)
	}
	if string(NewReader([]byte("abc")).Until('z')) != "abc" {
		t.Fatal("until without delimiter")
	}
	if _, err := ParseHex("abc"); err == nil {
		t.Fatal("odd hex")
	}
	if b, err := ParseHex("0A 0b\n"); err != nil || len(b) != 2 {
		t.Fatal("parse hex")
	}
}

func TestSignedMagnitude(t *testing.T) {
	if v := NewReader([]byte{0x80, 0, 0, 5}).SignedMagnitude32(); v != -5 {
		t.Fatalf("sm %d", v)
	}
	if v := NewReader([]byte{0x00, 0, 0, 5}).SignedMagnitude32(); v != 5 {
		t.Fatalf("sm %d", v)
	}
}

func TestBits(t *testing.T) {
	v := uint64(0b1011_0110)
	if !Check(v, 1) || Check(v, 0) || Check(v, 64) || Check(v, -1) {
		t.Fatal("check")
	}
	if Between(v, 2, 6) != 0b1101 || From(v, 4) != 0b1011 || To(v, 3) != 0b110 {
		t.Fatal("between/from/to")
	}
	if Between(v, 5, 5) != 0 || Between(^uint64(0), 0, 64) != ^uint64(0) || From(v, 70) != 0 {
		t.Fatal("bit edge cases")
	}
}

func TestWriterBounds(t *testing.T) {
	w := NewWriter(4)
	w.U16(0x0102)
	w.U16LE(0x0403)
	w.U8(5) // overflow
	if !errors.Is(w.Err(), protocol.ErrFrameTooLarge) {
		t.Fatalf("err %v", w.Err())
	}
	if _, err := w.Result(); err == nil {
		t.Fatal("result must fail")
	}
	w = NewWriter(64)
	w.U8(0)
	w.U16(0)
	w.U24(0x010203)
	w.U32(0)
	w.U64LE(1)
	w.I8(-1)
	w.I16(-1)
	w.I32(-1)
	w.I64(-1)
	w.Zero(2)
	w.String("ok")
	w.Hex("0aff")
	w.BCD(123456, 6)
	w.SetU16(1, 0xbeef)
	w.SetU8(0, 7)
	w.SetU32(3, 0xcafebabe)
	b, err := w.Result()
	if err != nil {
		t.Fatal(err)
	}
	if b[0] != 7 || b[1] != 0xbe || b[2] != 0xef || NewReader(b[3:]).U32() != 0xcafebabe {
		t.Fatal("set")
	}
	if tail := b[len(b)-3:]; tail[0] != 0x12 || tail[1] != 0x34 || tail[2] != 0x56 {
		t.Fatalf("bcd %x", tail)
	}
	w.SetU16(100, 1)
	if w.Err() == nil {
		t.Fatal("set out of range")
	}
	w = NewWriter(0)
	w.Hex("zz")
	if w.Err() == nil {
		t.Fatal("bad hex")
	}
	w = NewWriter(0)
	w.BCD(1, 3)
	if w.Err() == nil {
		t.Fatal("odd bcd")
	}
}

func FuzzReader(f *testing.F) {
	f.Add([]byte{1, 2, 3}, uint8(4))
	f.Add([]byte{}, uint8(0))
	f.Fuzz(func(t *testing.T, data []byte, n uint8) {
		r := NewReader(data)
		for i := 0; i < 64 && r.Err() == nil; i++ {
			switch (int(n) + i) % 9 {
			case 0:
				r.U8()
			case 1:
				r.U16LE()
			case 2:
				r.I24()
			case 3:
				r.U64()
			case 4:
				r.Read(int(n))
			case 5:
				r.BCD(int(n % 20))
			case 6:
				r.Hex(int(n % 8))
			case 7:
				r.BCDCoordinate()
			case 8:
				r.Until(n)
			}
		}
		if r.Offset() > r.Len() || r.Remaining() < 0 {
			t.Fatal("offset out of range")
		}
	})
}
