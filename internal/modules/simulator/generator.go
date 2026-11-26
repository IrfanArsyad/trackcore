package simulator

import (
	"fmt"
	"math/rand"
	"strconv"
	"strings"

	"trackcore/internal/protocol/checksum"
)

// IMEI returns a 15-digit IMEI: prefix + zero-padded n (14 digits) followed
// by the Luhn check digit (upstream Checksum.luhn).
func IMEI(prefix string, n int64) (string, error) {
	if n < 0 {
		return "", fmt.Errorf("simulator: negative device number")
	}
	for _, c := range prefix {
		if c < '0' || c > '9' {
			return "", fmt.Errorf("simulator: id prefix must be digits")
		}
	}
	if len(prefix) > 13 {
		return "", fmt.Errorf("simulator: id prefix longer than 13 digits")
	}
	num := strconv.FormatInt(n, 10)
	width := 14 - len(prefix)
	if len(num) > width {
		return "", fmt.Errorf("simulator: device number %d does not fit after prefix %q", n, prefix)
	}
	body := prefix + strings.Repeat("0", width-len(num)) + num
	v, err := strconv.ParseInt(body, 10, 64)
	if err != nil {
		return "", err
	}
	return body + strconv.FormatInt(checksum.Luhn(v), 10), nil
}

// Malformation kinds (TC-27-005).
const (
	MalTruncate = "truncate"
	MalBitFlip  = "bitflip"
	MalChecksum = "checksum"
	MalLength   = "oversize-length"
	MalGarbage  = "garbage"
)

// MalformKinds lists all kinds.
var MalformKinds = []string{MalTruncate, MalBitFlip, MalChecksum, MalLength, MalGarbage}

// Malform returns a corrupted copy of a valid frame and the kind applied:
// truncation, a flipped bit, a corrupted checksum/trailer region, an
// absurd length field or random garbage of similar size. The input is never
// modified; output is bounded to 2*len(frame)+16 bytes.
func Malform(rng *rand.Rand, frame []byte) ([]byte, string) {
	kind := MalformKinds[rng.Intn(len(MalformKinds))]
	return MalformKind(rng, frame, kind), kind
}

// MalformKind applies a specific malformation.
func MalformKind(rng *rand.Rand, frame []byte, kind string) []byte {
	if len(frame) == 0 {
		return []byte{0xff}
	}
	out := append([]byte(nil), frame...)
	switch kind {
	case MalTruncate:
		if len(out) == 1 {
			return []byte{}
		}
		return out[:1+rng.Intn(len(out)-1)]
	case MalBitFlip:
		i := rng.Intn(len(out))
		out[i] ^= 1 << uint(rng.Intn(8))
	case MalChecksum:
		// checksums/trailers sit at the end of every built-in frame
		for i := len(out) - 1; i >= 0 && i >= len(out)-4; i-- {
			out[i] ^= 0x5a
		}
	case MalLength:
		// length fields sit in the first header bytes (gt06 byte 2, teltonika 4..7)
		for i := 2; i < len(out) && i < 8; i++ {
			out[i] = 0xff
		}
	case MalGarbage:
		n := len(frame) + rng.Intn(16)
		out = make([]byte, n)
		rng.Read(out)
	default:
		out[0] ^= 0xff
	}
	return out
}

// Fragment splits data into chunks of 1..maxChunk bytes (TCP fragmentation
// generator). The concatenation of the chunks equals data.
func Fragment(rng *rand.Rand, data []byte, maxChunk int) [][]byte {
	if maxChunk < 1 {
		maxChunk = 1
	}
	var out [][]byte
	for len(data) > 0 {
		n := 1 + rng.Intn(maxChunk)
		if n > len(data) {
			n = len(data)
		}
		out = append(out, data[:n])
		data = data[n:]
	}
	return out
}

// MalformQuery corrupts an HTTP request target (invalid numbers or missing
// identifier) for HTTP protocols.
func MalformQuery(rng *rand.Rand, target string) string {
	switch rng.Intn(3) {
	case 0:
		return strings.Replace(target, "lat=", "lat=x", 1)
	case 1:
		if i := strings.Index(target, "id="); i >= 0 {
			return target[:i] + "xid=" + target[i+3:]
		}
		return target + "&id="
	default:
		return strings.Replace(target, "lon=", "lon=NaNx", 1)
	}
}
