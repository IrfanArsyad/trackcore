package admin

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"testing"
)

func seal(t *testing.T, plain []byte, chunk int) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := newEncryptWriter(&buf, "pass", cheapKDF, chunk)
	if err != nil {
		t.Fatal(err)
	}
	// write in odd-sized pieces to exercise buffering
	for p := plain; len(p) > 0; {
		n := 777
		if n > len(p) {
			n = len(p)
		}
		if _, err := w.Write(p[:n]); err != nil {
			t.Fatal(err)
		}
		p = p[n:]
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func open(b []byte, pass string) ([]byte, error) {
	r, err := NewDecryptReader(bytes.NewReader(b), pass)
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func TestBackupCryptoRoundTrip(t *testing.T) {
	const chunk = 1024
	for _, size := range []int{0, 1, chunk - 1, chunk, chunk + 1, 3 * chunk, 5*chunk + 17} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		ct := seal(t, plain, chunk)
		if !bytes.HasPrefix(ct, []byte(backupMagic)) {
			t.Fatalf("size %d: missing magic", size)
		}
		if bytes.Contains(ct, plain) && size > 16 {
			t.Fatalf("size %d: plaintext visible in ciphertext", size)
		}
		got, err := open(ct, "pass")
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("size %d: round trip failed: %v", size, err)
		}
		if err := VerifyBackup(bytes.NewReader(ct), "pass"); err != nil {
			t.Fatalf("size %d: verify: %v", size, err)
		}
	}
}

func TestBackupCryptoTamperDetection(t *testing.T) {
	const chunk = 1024
	plain := make([]byte, 4*chunk+100)
	_, _ = rand.Read(plain)
	ct := seal(t, plain, chunk)
	chunkCT := chunk + gcmTagLen

	if _, err := open(ct, "wrong"); !errors.Is(err, ErrBackupAuth) {
		t.Fatalf("wrong passphrase: want auth error, got %v", err)
	}
	// bit flips in header (bound as AAD), first chunk, last chunk
	for _, pos := range []int{20, backupHeaderLen + 5, len(ct) - 3} {
		c := append([]byte(nil), ct...)
		c[pos] ^= 0x01
		if _, err := open(c, "pass"); err == nil {
			t.Fatalf("bit flip at %d not detected", pos)
		}
	}
	// truncation exactly at a chunk boundary (drops the final chunk)
	if _, err := open(ct[:backupHeaderLen+2*chunkCT], "pass"); !errors.Is(err, ErrBackupAuth) {
		t.Fatalf("boundary truncation: want auth error, got %v", err)
	}
	// truncation inside a chunk
	if _, err := open(ct[:len(ct)-10], "pass"); !errors.Is(err, ErrBackupAuth) {
		t.Fatalf("mid truncation: want auth error, got %v", err)
	}
	// header only
	if _, err := open(ct[:backupHeaderLen], "pass"); !errors.Is(err, ErrBackupAuth) {
		t.Fatalf("empty body: want auth error, got %v", err)
	}
	// appended garbage
	if _, err := open(append(append([]byte(nil), ct...), 1, 2, 3), "pass"); !errors.Is(err, ErrBackupAuth) {
		t.Fatalf("appended data: want auth error, got %v", err)
	}
	// swapped chunks
	c := append([]byte(nil), ct...)
	a, b := c[backupHeaderLen:backupHeaderLen+chunkCT], c[backupHeaderLen+chunkCT:backupHeaderLen+2*chunkCT]
	tmp := append([]byte(nil), a...)
	copy(a, b)
	copy(b, tmp)
	if _, err := open(c, "pass"); !errors.Is(err, ErrBackupAuth) {
		t.Fatalf("reordered chunks: want auth error, got %v", err)
	}
	// not a backup at all / short header
	if _, err := open([]byte("PGDMP plain archive that is long enough to fill a header"), "pass"); !errors.Is(err, ErrBackupFormat) {
		t.Fatalf("foreign file: want format error, got %v", err)
	}
	if _, err := open([]byte("TC"), "pass"); !errors.Is(err, ErrBackupFormat) {
		t.Fatalf("short file: want format error, got %v", err)
	}
	// crafted KDF parameters are rejected before any key derivation
	c = append([]byte(nil), ct...)
	c[10], c[11], c[12], c[13] = 0xff, 0xff, 0xff, 0xff
	if _, err := open(c, "pass"); !errors.Is(err, ErrBackupFormat) {
		t.Fatalf("huge memory parameter: want format error, got %v", err)
	}
	if _, err := NewEncryptWriter(io.Discard, "", cheapKDF); !errors.Is(err, ErrNoPassphrase) {
		t.Fatalf("empty passphrase: %v", err)
	}
	if _, err := NewDecryptReader(bytes.NewReader(ct), ""); !errors.Is(err, ErrNoPassphrase) {
		t.Fatalf("empty passphrase decrypt: %v", err)
	}
}

func TestSanitizeDSN(t *testing.T) {
	cases := []struct{ in, clean, pass string }{
		{"postgres://owner:s3cr%40t@db:5432/trackcore?sslmode=disable", "postgres://owner@db:5432/trackcore?sslmode=disable", "s3cr@t"},
		{"postgres://owner@db/trackcore?password=qp&sslmode=require", "postgres://owner@db/trackcore?sslmode=require", "qp"},
		{"host=db user=owner password='a b\\'c' dbname=trackcore", "host=db user=owner dbname=trackcore", "a b'c"},
		{"host=db user=owner password=plain dbname=trackcore", "host=db user=owner dbname=trackcore", "plain"},
		{"host=db user=owner dbname=trackcore", "host=db user=owner dbname=trackcore", ""},
	}
	for _, c := range cases {
		clean, pass, err := sanitizeDSN(c.in)
		if err != nil || clean != c.clean || pass != c.pass {
			t.Fatalf("%q: got %q %q %v", c.in, clean, pass, err)
		}
	}
	if _, _, err := sanitizeDSN(" "); err == nil {
		t.Fatal("empty DSN accepted")
	}
}
