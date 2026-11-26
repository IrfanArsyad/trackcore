package identity

import (
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
)

// Hasher produces and verifies password hashes. New hashes are Argon2id PHC
// strings ($argon2id$v=19$m=..,t=..,p=..$salt$hash); legacy upstream hashes
// are verified so migrated accounts keep working and are rehashed on the
// next successful login.
type Hasher struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
	SaltLen int
	KeyLen  uint32
}

// NewHasher returns a hasher with the given Argon2id cost parameters.
func NewHasher(memoryKiB, iterations uint32, threads uint8) Hasher {
	if memoryKiB == 0 {
		memoryKiB = 64 * 1024
	}
	if iterations == 0 {
		iterations = 3
	}
	if threads == 0 {
		threads = 2
	}
	return Hasher{Memory: memoryKiB, Time: iterations, Threads: threads, SaltLen: 16, KeyLen: 32}
}

var b64 = base64.RawStdEncoding

// Hash returns an Argon2id PHC string for password.
func (h Hasher) Hash(password string) (string, error) {
	salt := make([]byte, h.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("identity: salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, h.Time, h.Memory, h.Threads, h.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, h.Memory, h.Time, h.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

type phc struct {
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	key     []byte
}

var errBadHash = errors.New("identity: malformed password hash")

func parsePHC(s string) (*phc, error) {
	parts := strings.Split(s, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, key
	if len(parts) != 6 || parts[1] != "argon2id" {
		return nil, errBadHash
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return nil, errBadHash
	}
	var p phc
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return nil, errBadHash
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil || n == 0 {
			return nil, errBadHash
		}
		switch k {
		case "m":
			p.memory = uint32(n)
		case "t":
			p.time = uint32(n)
		case "p":
			if n > 255 {
				return nil, errBadHash
			}
			p.threads = uint8(n)
		default:
			return nil, errBadHash
		}
	}
	if p.memory == 0 || p.time == 0 || p.threads == 0 || p.memory > 4<<20 || p.time > 100 {
		return nil, errBadHash
	}
	var err error
	if p.salt, err = b64.DecodeString(parts[4]); err != nil || len(p.salt) < 8 {
		return nil, errBadHash
	}
	if p.key, err = b64.DecodeString(parts[5]); err != nil || len(p.key) < 16 || len(p.key) > 128 {
		return nil, errBadHash
	}
	return &p, nil
}

// Verify checks password against a stored hash (and legacy salt). It
// returns ok and whether the hash should be replaced with a fresh Argon2id
// hash using the current parameters.
func (h Hasher) Verify(password, stored, legacySalt string) (ok, rehash bool) {
	if strings.HasPrefix(stored, "$argon2id$") {
		p, err := parsePHC(stored)
		if err != nil {
			return false, false
		}
		key := argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
		if subtle.ConstantTimeCompare(key, p.key) != 1 {
			return false, false
		}
		return true, p.memory != h.Memory || p.time != h.Time || p.threads != h.Threads || uint32(len(p.key)) != h.KeyLen
	}
	if legacySalt != "" {
		return verifyLegacy(password, stored, legacySalt), true
	}
	return false, false
}

// Upstream PBKDF2 parameters.
//
// Provenance: org.traccar.helper.Hashing (Traccar v6.17.0, Apache-2.0):
// current hashes are "PBKDF2WithHmacSHA256$<iterations>$<hex>" (200000
// iterations), legacy hashes are bare hex PBKDF2WithHmacSHA1 with 1000
// iterations; salt is a separate hex column; both use a 24-byte output.
const (
	legacyHashSize       = 24
	legacySHA1Iterations = 1000
	legacyMaxIterations  = 10_000_000
)

func verifyLegacy(password, stored, saltHex string) bool {
	salt, err := hex.DecodeString(saltHex)
	if err != nil || len(salt) == 0 {
		return false
	}
	var fn func() hash.Hash
	var iterations int
	var hashHex string
	parts := strings.Split(stored, "$")
	if len(parts) > 1 {
		if len(parts) != 3 || parts[0] != "PBKDF2WithHmacSHA256" {
			return false
		}
		n, err := strconv.Atoi(parts[1])
		if err != nil || n < 1 || n > legacyMaxIterations {
			return false
		}
		fn, iterations, hashHex = sha256.New, n, parts[2]
	} else {
		fn, iterations, hashHex = sha1.New, legacySHA1Iterations, parts[0]
	}
	want, err := hex.DecodeString(hashHex)
	if err != nil || len(want) == 0 || len(want) > 128 {
		return false
	}
	got := pbkdf2.Key([]byte(password), salt, iterations, legacyHashSize, fn)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// LegacyHash produces an upstream-format PBKDF2WithHmacSHA256 hash and salt
// (used by tests and the migration tooling to verify import compatibility).
func LegacyHash(password string, iterations int) (hashed, saltHex string, err error) {
	salt := make([]byte, legacyHashSize)
	if _, err := rand.Read(salt); err != nil {
		return "", "", err
	}
	key := pbkdf2.Key([]byte(password), salt, iterations, legacyHashSize, sha256.New)
	return "PBKDF2WithHmacSHA256$" + strconv.Itoa(iterations) + "$" + hex.EncodeToString(key), hex.EncodeToString(salt), nil
}

// LegacySHA1Hash produces the oldest upstream hash format (bare hex).
func LegacySHA1Hash(password string) (hashed, saltHex string, err error) {
	salt := make([]byte, legacyHashSize)
	if _, err := rand.Read(salt); err != nil {
		return "", "", err
	}
	key := pbkdf2.Key([]byte(password), salt, legacySHA1Iterations, legacyHashSize, sha1.New)
	return hex.EncodeToString(key), hex.EncodeToString(salt), nil
}
