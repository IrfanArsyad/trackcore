package admin

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

// Encrypted backup container (see BACKUP.md).
//
//	header (42 bytes, bound as AAD to every chunk):
//	  0  magic "TCBK"
//	  4  format version (1)
//	  5  KDF id (1 = Argon2id)
//	  6  argon2 time (uint32 BE)
//	 10  argon2 memory KiB (uint32 BE)
//	 14  argon2 threads (uint8)
//	 15  salt (16 random bytes)
//	 31  plaintext chunk size (uint32 BE)
//	 35  nonce prefix (7 random bytes)
//	body: sequence of AES-256-GCM sealed chunks. Every chunk except the last
//	holds exactly chunk-size plaintext bytes. Nonce = prefix(7) || counter(4 BE)
//	|| final(1) (STREAM construction), so reordering, truncation at a chunk
//	boundary and appended data are all detected.
const (
	backupMagic      = "TCBK"
	backupVersion    = 1
	kdfArgon2id      = 1
	backupHeaderLen  = 42
	noncePrefixLen   = 7
	gcmTagLen        = 16
	defaultChunkSize = 1 << 20
	minChunkSize     = 1 << 10
	maxChunkSize     = 16 << 20
)

// KDFParams are the Argon2id parameters used to derive the backup key.
type KDFParams struct {
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memoryKiB"`
	Threads   uint8  `json:"threads"`
}

// DefaultKDF follows the OWASP Argon2id recommendation with headroom.
var DefaultKDF = KDFParams{Time: 3, MemoryKiB: 64 * 1024, Threads: 4}

// Errors returned by the backup container.
var (
	ErrBackupFormat = errors.New("backup: not a TrackCore encrypted backup (bad header)")
	ErrBackupAuth   = errors.New("backup: authentication failed (wrong passphrase, corrupted or truncated file)")
	ErrNoPassphrase = errors.New("backup: backup.passphrase is not configured")
)

type backupHeader struct {
	kdf    KDFParams
	salt   [16]byte
	chunk  uint32
	prefix [noncePrefixLen]byte
}

func (h backupHeader) marshal() []byte {
	b := make([]byte, backupHeaderLen)
	copy(b, backupMagic)
	b[4] = backupVersion
	b[5] = kdfArgon2id
	binary.BigEndian.PutUint32(b[6:], h.kdf.Time)
	binary.BigEndian.PutUint32(b[10:], h.kdf.MemoryKiB)
	b[14] = h.kdf.Threads
	copy(b[15:31], h.salt[:])
	binary.BigEndian.PutUint32(b[31:35], h.chunk)
	copy(b[35:42], h.prefix[:])
	return b
}

func parseBackupHeader(b []byte) (backupHeader, error) {
	var h backupHeader
	if len(b) != backupHeaderLen || string(b[:4]) != backupMagic {
		return h, ErrBackupFormat
	}
	if b[4] != backupVersion {
		return h, fmt.Errorf("%w: unsupported version %d", ErrBackupFormat, b[4])
	}
	if b[5] != kdfArgon2id {
		return h, fmt.Errorf("%w: unsupported KDF %d", ErrBackupFormat, b[5])
	}
	h.kdf = KDFParams{Time: binary.BigEndian.Uint32(b[6:]), MemoryKiB: binary.BigEndian.Uint32(b[10:]), Threads: b[14]}
	copy(h.salt[:], b[15:31])
	h.chunk = binary.BigEndian.Uint32(b[31:35])
	copy(h.prefix[:], b[35:42])
	if err := h.kdf.validate(); err != nil {
		return h, fmt.Errorf("%w: %v", ErrBackupFormat, err)
	}
	if h.chunk < minChunkSize || h.chunk > maxChunkSize {
		return h, fmt.Errorf("%w: chunk size %d out of range", ErrBackupFormat, h.chunk)
	}
	return h, nil
}

// validate bounds the parameters so a crafted header cannot exhaust memory/CPU.
func (k KDFParams) validate() error {
	switch {
	case k.Time < 1 || k.Time > 16:
		return errors.New("argon2 time must be 1..16")
	case k.MemoryKiB < 8 || k.MemoryKiB > 1<<20:
		return errors.New("argon2 memory must be 8 KiB..1 GiB")
	case k.Threads < 1 || k.Threads > 64:
		return errors.New("argon2 threads must be 1..64")
	}
	return nil
}

func (h backupHeader) aead(passphrase string) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(passphrase), h.salt[:], h.kdf.Time, h.kdf.MemoryKiB, h.kdf.Threads, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func chunkNonce(prefix [noncePrefixLen]byte, counter uint32, final bool) []byte {
	n := make([]byte, 12)
	copy(n, prefix[:])
	binary.BigEndian.PutUint32(n[noncePrefixLen:], counter)
	if final {
		n[11] = 1
	}
	return n
}

type encryptWriter struct {
	w       io.Writer
	aead    cipher.AEAD
	hdr     backupHeader
	aad     []byte
	buf     []byte
	chunk   int
	counter uint32
	err     error
	closed  bool
}

// NewEncryptWriter writes the header to w and returns a writer that encrypts
// everything written to it. Close must be called to emit the final chunk.
func NewEncryptWriter(w io.Writer, passphrase string, kdf KDFParams) (io.WriteCloser, error) {
	return newEncryptWriter(w, passphrase, kdf, defaultChunkSize)
}

func newEncryptWriter(w io.Writer, passphrase string, kdf KDFParams, chunk int) (io.WriteCloser, error) {
	if passphrase == "" {
		return nil, ErrNoPassphrase
	}
	if err := kdf.validate(); err != nil {
		return nil, err
	}
	h := backupHeader{kdf: kdf, chunk: uint32(chunk)}
	if _, err := rand.Read(h.salt[:]); err != nil {
		return nil, err
	}
	if _, err := rand.Read(h.prefix[:]); err != nil {
		return nil, err
	}
	a, err := h.aead(passphrase)
	if err != nil {
		return nil, err
	}
	aad := h.marshal()
	if _, err := w.Write(aad); err != nil {
		return nil, err
	}
	return &encryptWriter{w: w, aead: a, hdr: h, aad: aad, chunk: chunk, buf: make([]byte, 0, chunk)}, nil
}

func (e *encryptWriter) seal(final bool) error {
	if e.counter == ^uint32(0) {
		return errors.New("backup: too many chunks")
	}
	n := len(e.buf)
	if n > e.chunk {
		n = e.chunk
	}
	out := e.aead.Seal(nil, chunkNonce(e.hdr.prefix, e.counter, final), e.buf[:n], e.aad)
	if _, err := e.w.Write(out); err != nil {
		return err
	}
	e.counter++
	e.buf = append(e.buf[:0], e.buf[n:]...)
	return nil
}

func (e *encryptWriter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	if e.closed {
		return 0, errors.New("backup: write after close")
	}
	written := 0
	for len(p) > 0 {
		room := e.chunk - len(e.buf)
		if room == 0 {
			// A full buffer is only sealed as non-final once more data arrives,
			// so the last chunk is always marked final on Close.
			if e.err = e.seal(false); e.err != nil {
				return written, e.err
			}
			continue
		}
		if room > len(p) {
			room = len(p)
		}
		e.buf = append(e.buf, p[:room]...)
		p = p[room:]
		written += room
	}
	return written, nil
}

func (e *encryptWriter) Close() error {
	if e.closed {
		return e.err
	}
	e.closed = true
	if e.err != nil {
		return e.err
	}
	e.err = e.seal(true)
	return e.err
}

type decryptReader struct {
	r       *bufio.Reader
	aead    cipher.AEAD
	hdr     backupHeader
	aad     []byte
	ct      []byte
	plain   []byte
	counter uint32
	done    bool
	err     error
}

// NewDecryptReader parses the header and returns a reader yielding the
// authenticated plaintext. Data is only returned for chunks that verified;
// callers that need whole-file integrity must read to io.EOF before using it.
func NewDecryptReader(r io.Reader, passphrase string) (io.Reader, error) {
	if passphrase == "" {
		return nil, ErrNoPassphrase
	}
	hb := make([]byte, backupHeaderLen)
	if _, err := io.ReadFull(r, hb); err != nil {
		return nil, ErrBackupFormat
	}
	h, err := parseBackupHeader(hb)
	if err != nil {
		return nil, err
	}
	a, err := h.aead(passphrase)
	if err != nil {
		return nil, err
	}
	size := int(h.chunk) + gcmTagLen
	return &decryptReader{r: bufio.NewReaderSize(r, size+1), aead: a, hdr: h, aad: hb, ct: make([]byte, size)}, nil
}

func (d *decryptReader) next() error {
	n, err := io.ReadFull(d.r, d.ct)
	final := false
	switch {
	case err == io.EOF || err == io.ErrUnexpectedEOF:
		final = true
	case err != nil:
		return err
	default:
		if _, perr := d.r.Peek(1); perr == io.EOF {
			final = true
		} else if perr != nil {
			return perr
		}
	}
	if n < gcmTagLen {
		return ErrBackupAuth
	}
	pt, oerr := d.aead.Open(d.ct[:0:0], chunkNonce(d.hdr.prefix, d.counter, final), d.ct[:n], d.aad)
	if oerr != nil {
		return ErrBackupAuth
	}
	if !final && len(pt) != int(d.hdr.chunk) {
		return ErrBackupAuth
	}
	d.counter++
	d.plain = pt
	d.done = final
	return nil
}

func (d *decryptReader) Read(p []byte) (int, error) {
	for len(d.plain) == 0 {
		if d.err != nil {
			return 0, d.err
		}
		if d.done {
			return 0, io.EOF
		}
		if err := d.next(); err != nil {
			d.err = err
			return 0, err
		}
	}
	n := copy(p, d.plain)
	d.plain = d.plain[n:]
	return n, nil
}

// VerifyBackup authenticates a whole container without keeping plaintext.
func VerifyBackup(r io.Reader, passphrase string) error {
	dr, err := NewDecryptReader(r, passphrase)
	if err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, dr)
	return err
}
