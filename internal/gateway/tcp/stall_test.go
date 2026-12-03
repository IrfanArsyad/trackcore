package tcp

import (
	"testing"
	"time"
)

type stallRead struct {
	at         time.Duration
	pending    int
	progressed bool
}

func TestStallDetector(t *testing.T) {
	const s, m = time.Second, time.Minute
	cases := []struct {
		name    string
		timeout time.Duration
		reads   []stallRead
		want    int // index of the read that closes the connection, -1 = never
	}{
		{"corrupt length swallows periodic messages", 2 * m, []stallRead{
			{0, 40, false}, {30 * s, 80, false}, {60 * s, 120, false}, {90 * s, 160, false}, {120 * s, 200, false}}, 4},
		{"slow reporting device needs three bursts", 2 * m, []stallRead{
			{0, 100, false}, {5 * m, 200, false}, {10 * m, 300, false}}, 2},
		{"leftover bytes then a fragmented frame", 2 * m, []stallRead{
			{0, 2, true}, {10 * m, 80, false}, {10*m + s, 120, false}, {10*m + 2*s, 2, true}}, -1},
		{"short keepalives waiting for a header", 2 * m, []stallRead{
			{0, 1, false}, {m, 2, false}, {2 * m, 3, false}, {3 * m, 4, false}}, -1},
		{"fragments close together are one burst", 2 * m, []stallRead{
			{0, 1000, false}, {s, 2000, false}, {2 * s, 3000, false}, {3 * s, 4000, false}}, -1},
		{"completed frames restart the clock", 2 * m, []stallRead{
			{0, 80, false}, {m, 90, false}, {2 * m, 70, true}, {3 * m, 100, false}, {3*m + 59*s, 120, false}}, -1},
		{"emptied buffer resets", 2 * m, []stallRead{
			{0, 80, false}, {m, 90, false}, {2 * m, 0, true}, {3 * m, 100, false}}, -1},
		{"disabled", 0, []stallRead{
			{0, 100, false}, {time.Hour, 200, false}, {2 * time.Hour, 300, false}, {3 * time.Hour, 400, false}}, -1},
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := newStallDetector(tc.timeout)
			got := -1
			for i, r := range tc.reads {
				if d.observe(base.Add(r.at), r.pending, r.progressed) {
					got = i
					break
				}
			}
			if got != tc.want {
				t.Fatalf("closed at read %d, want %d", got, tc.want)
			}
		})
	}
}
