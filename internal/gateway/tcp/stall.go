package tcp

import "time"

const (
	// stallMinPending and stallMinBursts keep healthy devices connected: a
	// few leftover bytes (trailing CRLF, padding) or a frame that is merely
	// fragmented never looks like lost framing.
	stallMinPending = 64
	stallMinBursts  = 3
	// stallBurstGap separates transmissions; reads closer together are
	// fragments of the same one.
	stallBurstGap = 2 * time.Second
)

// stallDetector recognises a connection whose framing is lost: a corrupt
// length field makes the adapter wait for bytes that never come while every
// following valid message is swallowed as payload. Incoming data keeps
// resetting the idle timeout, so without this check the device stays
// connected and its positions are neither stored nor acknowledged. Closing
// the connection makes the device reconnect and retransmit.
type stallDetector struct {
	timeout time.Duration // <= 0 disables the check
	gap     time.Duration
	since   time.Time
	last    time.Time
	bursts  int
}

func newStallDetector(timeout time.Duration) stallDetector {
	gap := stallBurstGap
	if g := timeout / 10; g < gap {
		gap = g
	}
	return stallDetector{timeout: timeout, gap: gap}
}

// observe records a read. pending is the number of unframed bytes left and
// progressed tells whether the read completed or skipped anything. It
// returns true when the connection must be closed.
func (d *stallDetector) observe(now time.Time, pending int, progressed bool) bool {
	if d.timeout <= 0 {
		return false
	}
	if pending == 0 {
		d.bursts = 0
		return false
	}
	if progressed || d.bursts == 0 {
		d.since, d.last, d.bursts = now, now, 1
		return false
	}
	if now.Sub(d.last) >= d.gap {
		d.bursts++
	}
	d.last = now
	return pending >= stallMinPending && d.bursts >= stallMinBursts && now.Sub(d.since) >= d.timeout
}
