package main

import (
	"math"
	"math/rand/v2"
	"time"
)

// Synthetic data only: no real vehicle, person or GPS payload is used.
// Coordinates stay inside a bounding box around Tangerang Selatan, Banten,
// Indonesia (BSD City, Serpong, Bintaro, Pamulang, Ciputat, Pondok Aren).

// BBox bounds generated coordinates.
type BBox struct{ MinLat, MaxLat, MinLon, MaxLon float64 }

// TangerangSelatan is the generation area.
var TangerangSelatan = BBox{MinLat: -6.3800, MaxLat: -6.2200, MinLon: 106.6300, MaxLon: 106.7800}

// Contains reports whether the point is inside the box.
func (b BBox) Contains(lat, lon float64) bool {
	return lat >= b.MinLat && lat <= b.MaxLat && lon >= b.MinLon && lon <= b.MaxLon
}

// DemoGroup is a device group to create.
type DemoGroup struct {
	Name   string
	Parent string // name of the parent group ("" = root)
}

// DemoDevice is a synthetic tracker.
type DemoDevice struct {
	UniqueID string // synthetic 15-digit IMEI-like identifier (TAC 990000 is not assigned to real devices)
	Name     string
	Group    string
	Category string
	Model    string
	Anchor   [2]float64 // lat, lon start point
}

// Groups of the demo tenant.
var Groups = []DemoGroup{
	{Name: "Tangerang Selatan"},
	{Name: "Logistics", Parent: "Tangerang Selatan"},
	{Name: "Field Service", Parent: "Tangerang Selatan"},
}

// Devices of the demo tenant.
var Devices = []DemoDevice{
	{UniqueID: "990000000000011", Name: "Truck BSD 01", Group: "Logistics", Category: "truck", Model: "GT06N", Anchor: [2]float64{-6.3015, 106.6527}},
	{UniqueID: "990000000000029", Name: "Van Serpong 02", Group: "Logistics", Category: "van", Model: "GT06N", Anchor: [2]float64{-6.3166, 106.6650}},
	{UniqueID: "990000000000037", Name: "Car Bintaro 03", Group: "Field Service", Category: "car", Model: "GT06N", Anchor: [2]float64{-6.2726, 106.7240}},
	{UniqueID: "990000000000045", Name: "Motor Pamulang 04", Group: "Field Service", Category: "motorcycle", Model: "GT06N", Anchor: [2]float64{-6.3427, 106.7380}},
	{UniqueID: "990000000000052", Name: "Pickup Ciputat 05", Group: "Field Service", Category: "pickup", Model: "GT06N", Anchor: [2]float64{-6.3075, 106.7559}},
	{UniqueID: "990000000000060", Name: "Bus Pondok Aren 06", Group: "Tangerang Selatan", Category: "bus", Model: "GT06N", Anchor: [2]float64{-6.2650, 106.7020}},
}

// Point is one generated fix.
type Point struct {
	Time     time.Time
	Lat, Lon float64
	SpeedKmh float64
	Course   float64 // degrees 0..359
	Ignition bool
}

// GenOptions control track generation.
type GenOptions struct {
	Seed     uint64
	End      time.Time     // last fix time (UTC)
	Duration time.Duration // history length
	Moving   time.Duration // sample interval while moving (default 60s)
	Parked   time.Duration // sample interval while stopped (default 5m)
}

const earthRadius = 6371000.0

// Track generates a plausible drive/park pattern for one device:
// alternating trips (20-60 km/h, gently turning heading, reflecting at the
// bounding box) and stops (5-40 minutes, ignition off), deterministic for a
// given seed and device.
func Track(d DemoDevice, idx int, o GenOptions) []Point {
	if o.Moving <= 0 {
		o.Moving = time.Minute
	}
	if o.Parked <= 0 {
		o.Parked = 5 * time.Minute
	}
	rng := rand.New(rand.NewPCG(o.Seed, uint64(idx)+1))
	t := o.End.Add(-o.Duration).UTC().Truncate(time.Second)
	end := o.End.UTC()
	lat, lon := d.Anchor[0], d.Anchor[1]
	heading := rng.Float64() * 360
	var out []Point
	moving := false
	phaseEnd := t
	speed := 0.0
	for !t.After(end) {
		if !t.Before(phaseEnd) {
			moving = !moving
			if moving {
				phaseEnd = t.Add(time.Duration(10+rng.IntN(50)) * time.Minute)
				speed = 20 + rng.Float64()*40
			} else {
				phaseEnd = t.Add(time.Duration(5+rng.IntN(35)) * time.Minute)
			}
		}
		step := o.Parked
		if moving {
			step = o.Moving
			heading = math.Mod(heading+rng.NormFloat64()*12+360, 360)
			speed = math.Max(5, math.Min(80, speed+rng.NormFloat64()*4))
			dist := speed / 3.6 * step.Seconds()
			nlat, nlon := move(lat, lon, heading, dist)
			if !TangerangSelatan.Contains(nlat, nlon) {
				heading = math.Mod(heading+180+rng.Float64()*40-20, 360)
				nlat, nlon = move(lat, lon, heading, dist)
				if !TangerangSelatan.Contains(nlat, nlon) {
					nlat, nlon = lat, lon
				}
			}
			lat, lon = nlat, nlon
			out = append(out, Point{Time: t, Lat: lat, Lon: lon, SpeedKmh: math.Round(speed), Course: math.Floor(heading), Ignition: true})
		} else {
			out = append(out, Point{Time: t, Lat: lat, Lon: lon, SpeedKmh: 0, Course: math.Floor(heading), Ignition: false})
		}
		t = t.Add(step)
	}
	return out
}

// move returns the destination point given a start, bearing and distance.
func move(lat, lon, bearing, dist float64) (float64, float64) {
	φ1, λ1, θ := lat*math.Pi/180, lon*math.Pi/180, bearing*math.Pi/180
	δ := dist / earthRadius
	φ2 := math.Asin(math.Sin(φ1)*math.Cos(δ) + math.Cos(φ1)*math.Sin(δ)*math.Cos(θ))
	λ2 := λ1 + math.Atan2(math.Sin(θ)*math.Sin(δ)*math.Cos(φ1), math.Cos(δ)-math.Sin(φ1)*math.Sin(φ2))
	return φ2 * 180 / math.Pi, λ2 * 180 / math.Pi
}
