package checksum

import "testing"

// Known-answer tests: Rocksoft/reveng catalogue check values for the ASCII
// string "123456789" (https://reveng.sourceforge.io/crc-catalogue/), which
// the upstream Checksum.Algorithm parameters reproduce.
func TestCRCCheckValues(t *testing.T) {
	check := []byte("123456789")
	cases := []struct {
		a    *Algorithm
		want uint32
	}{
		{CRC8EGTS, 0xF7}, // CRC-8/NRSC-5 parameters (poly 0x31, init 0xFF)
		{CRC8ROHC, 0xD0},
		{CRC8Dallas, 0xA1}, // CRC-8/MAXIM-DOW
		{CRC16IBM, 0xBB3D}, // CRC-16/ARC
		{CRC16X25, 0x906E}, // CRC-16/IBM-SDLC
		{CRC16Modbus, 0x4B37},
		{CRC16CCITTFalse, 0x29B1},
		{CRC16Kermit, 0x2189},
		{CRC16XModem, 0x31C3},
		{CRC32Standard, 0xCBF43926},
		{CRC32MPEG2, 0x0376E6E7},
	}
	for _, c := range cases {
		if got := c.a.Sum(check); got != c.want {
			t.Errorf("%s: got 0x%X want 0x%X", c.a.Name, got, c.want)
		}
	}
	if len(Presets()) != len(cases) {
		t.Fatalf("presets %d, cases %d", len(Presets()), len(cases))
	}
}

// Upstream protocol vectors: the CRC fields of real frames from the pinned
// upstream tests must verify.
func TestCRCUpstreamFrames(t *testing.T) {
	// Gt06ProtocolDecoderTest line 17 login: 78 78 0D 01 <imei 8> <serial 0001?> crc 3F04? -> X25 over len..serial
	// frame 78780D01086471700328358100093F040D0A: X25 over bytes[2:len-4] == 0x3F04
	f := []byte{0x0D, 0x01, 0x08, 0x64, 0x71, 0x70, 0x03, 0x28, 0x35, 0x81, 0x00, 0x09}
	if got := CRC16X25.Sum16(f); got != 0x3F04 {
		t.Fatalf("gt06 login X25 = 0x%04X", got)
	}
	// TeltonikaProtocolEncoderTest: codec12 "setdigout 11" frame CRC16/IBM over the data field = 0xBED5
	d := append([]byte{0x0c, 0x01, 0x05, 0x00, 0x00, 0x00, 0x0c}, []byte("setdigout 11")...)
	d = append(d, 0x01)
	if got := CRC16IBM.Sum16(d); got != 0xBED5 {
		t.Fatalf("teltonika codec12 CRC = 0x%04X", got)
	}
}

func TestEmptyInput(t *testing.T) {
	if CRC16X25.Sum(nil) != 0x0000 { // init 0xFFFF ^ xorout 0xFFFF
		t.Fatal("x25 empty")
	}
	if CRC16Modbus.Sum(nil) != 0xFFFF {
		t.Fatal("modbus empty")
	}
	if XOR(nil) != 0 || Sum8Add(nil) != 0 {
		t.Fatal("simple sums")
	}
}

func TestSimpleChecksums(t *testing.T) {
	if got := XOR([]byte{0x01, 0x02, 0x80}); got != 0x83 {
		t.Fatalf("xor %x", got)
	}
	// NMEA: $GPGGA... classic example
	if got := NMEA("GPGLL,5300.97914,N,00259.98174,E,125926,A"); got != "*28" {
		t.Fatalf("nmea %s", got)
	}
	if got := Sum8Add([]byte{0xff, 0x02}); got != 0x01 {
		t.Fatalf("sum %x", got)
	}
	if Modulo256([]byte{200, 100}) != 44 {
		t.Fatal("modulo256")
	}
	if SumString("AB") != "83" {
		t.Fatalf("sum string %s", SumString("AB"))
	}
}

func TestLuhn(t *testing.T) {
	// IMEI 490154203237518 (example from GSMA / Wikipedia)
	if d := Luhn(49015420323751); d != 8 {
		t.Fatalf("luhn %d", d)
	}
	if !LuhnValid("490154203237518") || LuhnValid("490154203237517") || LuhnValid("49a") || LuhnValid("") {
		t.Fatal("luhn valid")
	}
	if Luhn(0) != 0 {
		t.Fatal("luhn zero")
	}
}

func TestInternetAndUpstreamIP(t *testing.T) {
	// RFC 1071 example: 0x0001 0xf203 0xf4f5 0xf6f7 -> sum 0xddf2 -> checksum 0x220d
	b := []byte{0x00, 0x01, 0xf2, 0x03, 0xf4, 0xf5, 0xf6, 0xf7}
	if got := Internet(b); got != 0x220d {
		t.Fatalf("internet 0x%x", got)
	}
	// Upstream Checksum.ip sums bytes (not 16-bit words); for small inputs no
	// fold occurs: sum = 1+2+3 = 6 -> ~6 & 0xffff.
	if got := IP([]byte{1, 2, 3}); got != 0xfff9 {
		t.Fatalf("ip 0x%x", got)
	}
	// carry fold reproduces upstream precedence: ((sum&0xffff)+sum)>>16
	big := make([]byte, 300)
	for i := range big {
		big[i] = 0xff
	}
	// sum = 76500 (0x12AD4): fold -> ((0x2AD4)+0x12AD4)>>16 = 0x1 ; then ~1
	if got := IP(big); got != 0xfffe {
		t.Fatalf("ip fold 0x%x", got)
	}
}

func TestNewPanicsOnBadWidth(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	New("bad", 12, 1, 0, false, false, 0)
}

func BenchmarkCRC16X25(b *testing.B) {
	data := make([]byte, 256)
	b.SetBytes(int64(len(data)))
	for i := 0; i < b.N; i++ {
		CRC16X25.Sum(data)
	}
}
