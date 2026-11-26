package positions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"

	"trackcore/internal/protocol"
)

// Message identity (TC-06-005).
//
// A position is identified per device by (fix_time, message_key). Adapters
// that know the protocol-level identity (sequence number, record index,
// packet CRC...) set protocol.Position.MessageKey; it is stored prefixed
// with "m:". Otherwise the key is a deterministic hash ("h:") of the decoded
// fix: fix time, coordinates, speed, course, validity and the attributes
// that the decoder produced (server-computed keys excluded). A device
// retransmitting an un-ACKed frame therefore produces the same key and the
// unique index positions_dedupe drops the replay inside the same
// transaction, so no duplicate domain effects (outbox events) occur.

// maxMessageKey bounds protocol supplied keys; longer keys are hashed.
const maxMessageKey = 128

// serverComputed lists attributes TrackCore adds itself; they are excluded
// from the identity hash so re-processing yields the same key.
var serverComputed = map[string]bool{
	attrDistance: true, attrTotalDistance: true, attrHours: true, attrMotion: true,
	attrApproximate: true, attrInvalidFix: true, "geolocation": true, "matched": true,
}

// MessageKey returns the dedupe key of a normalized decoded position.
func MessageKey(p *protocol.Position) string {
	if k := strings.TrimSpace(p.MessageKey); k != "" {
		if len(k) <= maxMessageKey {
			return "m:" + k
		}
		sum := sha256.Sum256([]byte(k))
		return "m#" + hex.EncodeToString(sum[:16])
	}
	h := sha256.New()
	w := func(s string) { h.Write([]byte(s)); h.Write([]byte{0}) }
	w(strconv.FormatInt(p.FixTime.UnixMicro(), 10))
	w(strconv.FormatInt(p.DeviceTime.UnixMicro(), 10))
	w(fmtFloat(p.Latitude))
	w(fmtFloat(p.Longitude))
	w(fmtFloat(p.Altitude))
	w(fmtFloat(p.Speed))
	w(fmtFloat(p.Course))
	w(strconv.FormatBool(p.Valid))
	keys := make([]string, 0, len(p.Attributes))
	for k := range p.Attributes {
		if !serverComputed[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		b, _ := json.Marshal(p.Attributes[k]) // maps encode with sorted keys
		w(k)
		w(string(b))
	}
	return "h:" + hex.EncodeToString(h.Sum(nil)[:16])
}

// fmtFloat renders with fixed precision so float noise below the stored
// precision does not change the identity.
func fmtFloat(f float64) string {
	if f == 0 || math.IsNaN(f) {
		return "0"
	}
	return strconv.FormatFloat(f, 'f', 7, 64)
}
