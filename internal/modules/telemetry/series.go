package telemetry

import (
	"math"
	"time"

	"trackcore/internal/core/contracts"
)

// seriesBuilder aggregates positions into per-key series in Go
// (TC-11-007). In bucket mode every bucket in [from,to) is present and
// empty buckets carry explicit nulls; in raw mode one point per position is
// emitted with a null value when the position lacks the key.
type seriesBuilder struct {
	q        SeriesQuery
	series   []Series
	accs     [][]bucketAcc // per key, per bucket
	inferred []bool
}

type bucketAcc struct {
	count     int
	numCount  int
	sum       float64
	min, max  float64
	trueCount int
	boolCount int
	last      any
}

func newSeriesBuilder(q SeriesQuery) *seriesBuilder {
	b := &seriesBuilder{q: q, inferred: make([]bool, len(q.Keys))}
	for _, k := range q.Keys {
		s, known := Lookup(k)
		b.series = append(b.series, Series{Key: k, Unit: s.Unit, ValueType: s.ValueType, Category: s.Category, Known: known, Points: []SeriesPoint{}})
	}
	if q.Bucket > 0 {
		n := int(bucketCount(q.From, q.To, q.Bucket))
		b.accs = make([][]bucketAcc, len(q.Keys))
		for i := range b.accs {
			b.accs[i] = make([]bucketAcc, n)
		}
	}
	return b
}

// coreValues exposes position fields that are addressable as series keys.
func coreValues(p *contracts.Position) map[string]any {
	return map[string]any{
		"latitude": p.Latitude, "longitude": p.Longitude, "altitude": p.Altitude,
		"speed": p.Speed, "course": p.Course, "accuracy": p.Accuracy, "valid": p.Valid,
	}
}

func (b *seriesBuilder) valueType(i int, v any) string {
	s := &b.series[i]
	if !s.Known && !b.inferred[i] && v != nil {
		s.ValueType = InferType(v)
		b.inferred[i] = true
	}
	return s.ValueType
}

func (b *seriesBuilder) add(p *contracts.Position) {
	if p.FixTime.Before(b.q.From) || !p.FixTime.Before(b.q.To) {
		return
	}
	core := coreValues(p)
	for i, k := range b.q.Keys {
		v, ok := Value(core, p.Attributes, k)
		if b.q.Bucket == 0 {
			pt := SeriesPoint{T: p.FixTime.UTC()}
			if ok && v != nil {
				r := Decode(k, v)
				if !r.Known {
					r.ValueType = b.valueType(i, v)
				}
				pt.Count = 1
				switch {
				case r.Number != nil && (r.ValueType == TypeNumber || r.ValueType == TypeInteger):
					f := *r.Number
					pt.Value, pt.Min, pt.Max, pt.Avg = f, &f, &f, &f
				case r.Bool != nil && r.ValueType == TypeBoolean:
					pt.Value = *r.Bool
				case r.Text != nil:
					pt.Value = *r.Text
				default:
					pt.Value = v // object / unconvertible: preserved verbatim
				}
			}
			b.series[i].Points = append(b.series[i].Points, pt)
			continue
		}
		if !ok || v == nil {
			continue
		}
		idx := int(p.FixTime.Sub(b.q.From) / b.q.Bucket)
		if idx < 0 || idx >= len(b.accs[i]) {
			continue
		}
		vt := b.series[i].ValueType
		if !b.series[i].Known {
			vt = b.valueType(i, v)
		}
		a := &b.accs[i][idx]
		a.count++
		switch vt {
		case TypeNumber, TypeInteger:
			if f, okF := ToFloat(v); okF {
				if a.numCount == 0 || f < a.min {
					a.min = f
				}
				if a.numCount == 0 || f > a.max {
					a.max = f
				}
				a.numCount++
				a.sum += f
			}
		case TypeBoolean:
			if bv, okB := ToBool(v); okB {
				a.boolCount++
				if bv {
					a.trueCount++
				}
			}
		default:
			if t, okT := toText(v); okT {
				a.last = t
			} else {
				a.last = v
			}
		}
	}
}

func (b *seriesBuilder) result() []Series {
	if b.q.Bucket == 0 {
		return b.series
	}
	for i := range b.series {
		vt := b.series[i].ValueType
		pts := make([]SeriesPoint, len(b.accs[i]))
		for j, a := range b.accs[i] {
			pt := SeriesPoint{T: b.q.From.Add(time.Duration(j) * b.q.Bucket).UTC(), Count: a.count}
			switch vt {
			case TypeNumber, TypeInteger:
				if a.numCount > 0 {
					mn, mx, avg := a.min, a.max, a.sum/float64(a.numCount)
					if math.IsInf(avg, 0) || math.IsNaN(avg) {
						break
					}
					pt.Value, pt.Min, pt.Max, pt.Avg = avg, &mn, &mx, &avg
				}
			case TypeBoolean:
				if a.boolCount > 0 {
					ratio := float64(a.trueCount) / float64(a.boolCount)
					zero, one := 0.0, 1.0
					mn, mx := one, zero
					if a.trueCount < a.boolCount {
						mn = zero
					}
					if a.trueCount > 0 {
						mx = one
					}
					pt.Value, pt.Min, pt.Max, pt.Avg = ratio, &mn, &mx, &ratio
				}
			default:
				if a.count > 0 {
					pt.Value = a.last
				}
			}
			pts[j] = pt
		}
		b.series[i].Points = pts
	}
	return b.series
}
