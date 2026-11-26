package simulator

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"sync"
	"time"

	"trackcore/internal/protocol"
)

// maxResponseBuffer bounds unparsed server bytes per connection.
const maxResponseBuffer = 64 << 10

// device is one virtual tracker (TC-27-001). Each device runs in its own
// goroutine; only that goroutine writes to its connection, a per-connection
// reader goroutine parses server responses for ACK accounting.
type device struct {
	r      *Runner
	idx    int
	uid    string
	target Target
	stream protocol.SimBuilder
	http   protocol.SimHTTPBuilder
	veh    *Vehicle
	rng    *rand.Rand
	pc     *ProtocolCounters

	seq       int
	ticks     int
	buf       []protocol.Sample // offline buffer (TC-27-004)
	stormSeen bool
}

func (d *device) nextSeq(n int) int {
	s := d.seq
	d.seq = (d.seq + n) & 0xffff
	return s
}

// stormCh returns the storm signal until it has been handled once.
func (d *device) stormCh() <-chan struct{} {
	if d.stormSeen {
		return nil
	}
	return d.r.storm
}

func (d *device) bufferSample(s protocol.Sample) {
	m := d.r.m
	if d.r.cfg.OfflineBuffer <= 0 {
		m.BufferDropped.Add(1)
		return
	}
	d.buf = append(d.buf, s)
	m.Buffered.Add(1)
	if over := len(d.buf) - d.r.cfg.OfflineBuffer; over > 0 {
		d.buf = append(d.buf[:0], d.buf[over:]...)
		m.Buffered.Add(int64(-over))
		m.BufferDropped.Add(uint64(over))
	}
}

func (d *device) jitter(base time.Duration) time.Duration {
	if base <= 0 {
		return 0
	}
	return base/2 + time.Duration(d.rng.Int63n(int64(base)))
}

// offlineWait waits dur while the vehicle keeps producing samples into the
// offline buffer. It returns false when ctx ended.
func (d *device) offlineWait(ctx context.Context, dur time.Duration) bool {
	timer := time.NewTimer(dur)
	defer timer.Stop()
	tick := time.NewTicker(d.r.cfg.Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return true
		case now := <-tick.C:
			d.bufferSample(d.veh.Next(now))
		}
	}
}

func (d *device) run(ctx context.Context) {
	if d.http != nil {
		d.runHTTP(ctx)
		return
	}
	d.runStream(ctx)
}

// ---------------------------------------------------------------- stream (TCP/UDP)

type link struct {
	conn    net.Conn
	mu      sync.Mutex
	pending []time.Time
	ackCh   chan struct{}
	done    chan struct{}
}

func newLink(c net.Conn) *link {
	return &link{conn: c, ackCh: make(chan struct{}, 1), done: make(chan struct{})}
}

func (l *link) expect(n int, at time.Time) {
	if n <= 0 {
		return
	}
	l.mu.Lock()
	for i := 0; i < n; i++ {
		l.pending = append(l.pending, at)
	}
	l.mu.Unlock()
}

func (l *link) ack(now time.Time) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.pending) == 0 {
		return 0, false
	}
	t := l.pending[0]
	l.pending = l.pending[1:]
	select {
	case l.ackCh <- struct{}{}:
	default:
	}
	return now.Sub(t), true
}

func (l *link) pendingN() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pending)
}

func (l *link) expire(now time.Time, timeout time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for n < len(l.pending) && now.Sub(l.pending[n]) > timeout {
		n++
	}
	l.pending = l.pending[n:]
	return n
}

func (d *device) network() string {
	if d.target.Transport == protocol.UDP {
		return "udp"
	}
	return "tcp"
}

func (d *device) runStream(ctx context.Context) {
	m := d.r.m
	backoff := 200 * time.Millisecond
	for ctx.Err() == nil {
		dialer := net.Dialer{Timeout: d.r.cfg.DialTimeout}
		conn, err := dialer.DialContext(ctx, d.network(), d.target.Addr)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.ConnectErrors.Add(1)
			m.Error("connect")
			if !d.offlineWait(ctx, d.jitter(backoff)) {
				return
			}
			if backoff *= 2; backoff > 10*time.Second {
				backoff = 10 * time.Second
			}
			continue
		}
		backoff = 200 * time.Millisecond
		m.ConnOpen()
		l := newLink(conn)
		go d.read(l)
		reason := d.session(ctx, l)
		_ = conn.Close()
		<-l.done
		m.ConnClose()
		if lost := l.pendingN(); lost > 0 {
			m.AckTimeouts.Add(uint64(lost))
		}
		if ctx.Err() != nil {
			return
		}
		m.Reconnects.Add(1)
		if reason == "storm" {
			continue // reconnect storm: everybody reconnects at once
		}
		m.Error("disconnect_" + reason)
		if !d.offlineWait(ctx, d.jitter(backoff)) {
			return
		}
	}
}

func (d *device) read(l *link) {
	defer close(l.done)
	m := d.r.m
	tr := d.target.Transport
	tmp := make([]byte, 4096)
	var buf []byte
	for {
		n, err := l.conn.Read(tmp)
		if n > 0 {
			m.BytesIn.Add(uint64(n))
			now := time.Now()
			if tr == protocol.UDP {
				d.onResponse(l, now)
			} else {
				buf = append(buf, tmp[:n]...)
				for len(buf) > 0 {
					k, serr := d.stream.SimSplitResponse(tr, buf)
					if errors.Is(serr, protocol.ErrNeedMore) {
						break
					}
					if serr != nil || k <= 0 || k > len(buf) {
						m.Error("bad_response")
						buf = buf[:0]
						break
					}
					d.onResponse(l, now)
					buf = buf[k:]
				}
				if len(buf) > maxResponseBuffer {
					m.Error("response_overflow")
					buf = buf[:0]
				}
				if len(buf) == 0 {
					buf = nil
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (d *device) onResponse(l *link, now time.Time) {
	m := d.r.m
	if lat, ok := l.ack(now); ok {
		m.Acks.Add(1)
		d.pc.Acked.Add(1)
		m.Latency.Observe(lat)
		return
	}
	m.Unsolicited.Add(1) // commands or responses after an ACK timeout
}

func (d *device) write(l *link, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	_ = l.conn.SetWriteDeadline(time.Now().Add(d.r.cfg.AckTimeout))
	m := d.r.m
	m.BytesOut.Add(uint64(len(data)))
	if d.r.cfg.Fragment && d.target.Transport == protocol.TCP && len(data) > 1 {
		m.Fragmented.Add(1)
		for _, c := range Fragment(d.rng, data, d.r.cfg.FragmentMax) {
			if _, err := l.conn.Write(c); err != nil {
				return err
			}
		}
		return nil
	}
	_, err := l.conn.Write(data)
	return err
}

func (d *device) send(l *link, msg protocol.SimMessage, samples int) error {
	m := d.r.m
	l.expect(msg.Acks, time.Now())
	m.AcksExpected.Add(uint64(msg.Acks))
	m.Messages.Add(1)
	if samples > 0 {
		m.Samples.Add(uint64(samples))
		d.pc.Samples.Add(uint64(samples))
	}
	return d.write(l, msg.Data)
}

func (d *device) sendSamples(l *link, ss []protocol.Sample) error {
	msg, err := d.stream.SimPositions(d.target.Transport, d.uid, d.nextSeq(len(ss)), ss)
	if err != nil {
		d.r.m.Error("build")
		return nil // unencodable sample: skip, keep the connection
	}
	return d.send(l, msg, len(ss))
}

func (d *device) waitAcks(ctx context.Context, l *link) bool {
	deadline := time.NewTimer(d.r.cfg.AckTimeout)
	defer deadline.Stop()
	for l.pendingN() > 0 {
		select {
		case <-ctx.Done():
			return false
		case <-l.done:
			return false
		case <-deadline.C:
			return false
		case <-l.ackCh:
		}
	}
	return true
}

func (d *device) flush(l *link) error {
	batch := d.r.cfg.Batch
	if batch < 1 {
		batch = 1
	}
	for len(d.buf) > 0 {
		n := batch
		if n > len(d.buf) {
			n = len(d.buf)
		}
		if err := d.sendSamples(l, d.buf[:n]); err != nil {
			return err
		}
		d.buf = d.buf[n:]
		d.r.m.Buffered.Add(int64(-n))
	}
	d.buf = nil
	return nil
}

// session runs one connection and returns why it ended.
func (d *device) session(ctx context.Context, l *link) string {
	m := d.r.m
	tr := d.target.Transport
	login, err := d.stream.SimLogin(tr, d.uid, d.nextSeq(1))
	if err != nil {
		m.Error("build")
		return "build"
	}
	if len(login.Data) > 0 {
		if err := d.send(l, login, 0); err != nil {
			return "write"
		}
		if login.Acks > 0 && !d.waitAcks(ctx, l) {
			if ctx.Err() != nil {
				return "stop"
			}
			m.Error("login_timeout")
			return "login"
		}
	}
	if err := d.flush(l); err != nil {
		return "write"
	}
	// de-synchronise devices unless a storm just aligned them on purpose
	first := time.NewTimer(time.Duration(d.rng.Int63n(int64(d.r.cfg.Interval))))
	defer first.Stop()
	select {
	case <-ctx.Done():
		return "stop"
	case <-first.C:
	case <-l.done:
		return "closed"
	}
	tick := time.NewTicker(d.r.cfg.Interval)
	defer tick.Stop()
	for {
		now := time.Now()
		if n := l.expire(now, d.r.cfg.AckTimeout); n > 0 {
			m.AckTimeouts.Add(uint64(n))
		}
		s := d.veh.Next(now)
		if err := d.sendSamples(l, []protocol.Sample{s}); err != nil {
			d.bufferSample(s)
			return "write"
		}
		d.ticks++
		if hb := d.r.cfg.Heartbeat; hb > 0 && d.ticks%hb == 0 {
			if msg, err := d.stream.SimHeartbeat(tr, d.uid, d.nextSeq(1)); err == nil && len(msg.Data) > 0 {
				if err := d.send(l, msg, 0); err != nil {
					return "write"
				}
			}
		}
		if p := d.r.cfg.Malformed; p > 0 && d.rng.Float64() < p {
			if msg, err := d.stream.SimPositions(tr, d.uid, d.seq, []protocol.Sample{s}); err == nil {
				bad, kind := Malform(d.rng, msg.Data)
				m.Malformed.Add(1)
				m.Error("malformed_" + kind)
				if err := d.write(l, bad); err != nil {
					return "write"
				}
			}
		}
		select {
		case <-ctx.Done():
			return "stop"
		case <-d.stormCh():
			d.stormSeen = true
			return "storm"
		case <-l.done:
			return "closed"
		case <-tick.C:
		}
	}
}

// ---------------------------------------------------------------- HTTP

func (d *device) runHTTP(ctx context.Context) {
	first := time.NewTimer(time.Duration(d.rng.Int63n(int64(d.r.cfg.Interval))))
	select {
	case <-ctx.Done():
		first.Stop()
		return
	case <-first.C:
	}
	tick := time.NewTicker(d.r.cfg.Interval)
	defer tick.Stop()
	for {
		now := time.Now()
		s := d.veh.Next(now)
		if p := d.r.cfg.Malformed; p > 0 && d.rng.Float64() < p {
			d.httpMalformed(ctx, s)
		}
		// flush the offline buffer first, oldest first
		ok := true
		for len(d.buf) > 0 && ok {
			if d.httpSend(ctx, d.buf[0]) {
				d.buf = d.buf[1:]
				d.r.m.Buffered.Add(-1)
			} else {
				ok = false
			}
		}
		if !ok || !d.httpSend(ctx, s) {
			d.bufferSample(s)
		}
		select {
		case <-ctx.Done():
			return
		case <-d.stormCh():
			d.stormSeen = true
			d.r.m.Reconnects.Add(1)
		case <-tick.C:
		}
	}
}

// httpSend posts one sample; false means the sample must be retried later.
func (d *device) httpSend(ctx context.Context, s protocol.Sample) bool {
	m := d.r.m
	method, target, ct, body, err := d.http.SimRequest(d.uid, s)
	if err != nil {
		m.Error("build")
		return true
	}
	status, lat, err := d.httpDo(ctx, method, target, ct, body)
	if err != nil {
		if ctx.Err() == nil {
			m.ConnectErrors.Add(1)
			m.Error("http_connect")
		}
		return false
	}
	m.Messages.Add(1)
	m.Samples.Add(1)
	d.pc.Samples.Add(1)
	m.AcksExpected.Add(1)
	if status == http.StatusOK {
		m.Acks.Add(1)
		d.pc.Acked.Add(1)
		m.Latency.Observe(lat)
		return true
	}
	m.Error(fmt.Sprintf("http_%d", status))
	return status < 500 // 5xx: server could not persist, retry later
}

func (d *device) httpMalformed(ctx context.Context, s protocol.Sample) {
	method, target, ct, body, err := d.http.SimRequest(d.uid, s)
	if err != nil {
		return
	}
	d.r.m.Malformed.Add(1)
	status, _, err := d.httpDo(ctx, method, MalformQuery(d.rng, target), ct, body)
	if err == nil {
		d.r.m.Error(fmt.Sprintf("malformed_http_%d", status))
	}
}

func (d *device) httpDo(ctx context.Context, method, target, ct string, body []byte) (int, time.Duration, error) {
	rctx, cancel := context.WithTimeout(ctx, d.r.cfg.AckTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, method, "http://"+d.target.Addr+target, bytes.NewReader(body))
	if err != nil {
		return 0, 0, err
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	d.r.m.BytesOut.Add(uint64(len(target) + len(body)))
	start := time.Now()
	resp, err := d.r.client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	d.r.m.BytesIn.Add(uint64(n))
	return resp.StatusCode, time.Since(start), nil
}
