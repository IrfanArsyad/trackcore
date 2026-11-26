package simulator

import (
	"math"
	"math/rand"
	"time"

	"trackcore/internal/protocol"
)

// Behaviour tunes the vehicle model (TC-27-003).
type Behaviour struct {
	SpeedMinKph float64 // cruising speed range while moving
	SpeedMaxKph float64
	// StopProb is the per-sample probability of starting a stop (ignition
	// off) lasting StopSamples samples.
	StopProb    float64
	StopSamples int
	// SensorProb is the probability a sample carries sensors (battery,
	// power, fuel, temperature, odometer, cell).
	SensorProb float64
	// AlarmProb is the per-sample probability of an alarm.
	AlarmProb float64
}

// DefaultBehaviour is a city-traffic profile.
func DefaultBehaviour() Behaviour {
	return Behaviour{SpeedMinKph: 20, SpeedMaxKph: 60, StopProb: 0.02, StopSamples: 10, SensorProb: 1, AlarmProb: 0.005}
}

// Alarms emitted by the simulator (protocol.Alarm* values every built-in
// builder can represent).
var Alarms = []string{protocol.AlarmSOS, protocol.AlarmOverspeed, protocol.AlarmPowerCut, protocol.AlarmVibration,
	protocol.AlarmLowBattery, protocol.AlarmGeofenceEnter, protocol.AlarmGeofenceExit}

// Vehicle is one simulated vehicle driving a route. It is not safe for
// concurrent use; each device owns one.
type Vehicle struct {
	b        Behaviour
	route    *Route
	rng      *rand.Rand
	dist     float64 // metres along the route
	speedKph float64
	stopLeft int
	battery  float64
	fuel     float64
	odo      float64
	temp     float64
	last     time.Time
	cellID   int64
}

// NewVehicle starts a vehicle at offset metres along route with a seeded RNG.
func NewVehicle(b Behaviour, route *Route, offset float64, seed int64) *Vehicle {
	if b.SpeedMaxKph < b.SpeedMinKph {
		b.SpeedMinKph, b.SpeedMaxKph = b.SpeedMaxKph, b.SpeedMinKph
	}
	if b.StopSamples <= 0 {
		b.StopSamples = 1
	}
	rng := rand.New(rand.NewSource(seed))
	return &Vehicle{b: b, route: route, rng: rng, dist: offset,
		speedKph: b.SpeedMinKph + rng.Float64()*(b.SpeedMaxKph-b.SpeedMinKph),
		battery:  4.0 + rng.Float64()*0.2, fuel: 40 + rng.Float64()*55, temp: 24 + rng.Float64()*6,
		cellID: 10000 + rng.Int63n(50000)}
}

// Next advances the model to now and returns the device sample.
func (v *Vehicle) Next(now time.Time) protocol.Sample {
	dt := 0.0
	if !v.last.IsZero() {
		dt = now.Sub(v.last).Seconds()
		if dt < 0 {
			dt = 0
		}
		if dt > 3600 {
			dt = 3600
		}
	}
	v.last = now
	ignition := true
	switch {
	case v.stopLeft > 0:
		v.stopLeft--
		ignition = false
		v.speedKph = 0
	case v.b.StopProb > 0 && v.rng.Float64() < v.b.StopProb:
		v.stopLeft = v.b.StopSamples - 1
		ignition = false
		v.speedKph = 0
	default:
		if v.speedKph == 0 {
			v.speedKph = v.b.SpeedMinKph
		}
		// bounded random walk inside the cruising range
		v.speedKph += (v.rng.Float64() - 0.5) * 0.2 * (v.b.SpeedMaxKph - v.b.SpeedMinKph + 1)
		v.speedKph = math.Max(v.b.SpeedMinKph, math.Min(v.b.SpeedMaxKph, v.speedKph))
	}
	speed := protocol.MpsFromKph(v.speedKph)
	moved := speed * dt
	v.dist += moved
	v.odo += moved
	p, course := v.route.At(v.dist)
	s := protocol.Sample{Time: now.UTC(), Latitude: p.Lat, Longitude: p.Lon, Altitude: 30 + 10*math.Sin(v.dist/500),
		Speed: speed, Course: math.Round(course), Satellites: 6 + v.rng.Intn(7), Valid: true, Ignition: ignition}
	if v.b.SensorProb > 0 && v.rng.Float64() < v.b.SensorProb {
		v.battery = math.Max(3.5, math.Min(4.2, v.battery+(v.rng.Float64()-0.5)*0.01))
		v.fuel = math.Max(5, v.fuel-moved/1000*0.08)
		v.temp = math.Max(-10, math.Min(60, v.temp+(v.rng.Float64()-0.5)*0.4))
		s.Battery = math.Round(v.battery*100) / 100
		if ignition {
			s.Power = math.Round((13.6+v.rng.Float64()*0.6)*100) / 100
		} else {
			s.Power = math.Round((12.2+v.rng.Float64()*0.4)*100) / 100
		}
		s.Fuel = math.Round(v.fuel)
		s.Temperature = math.Round(v.temp*10) / 10
		s.Odometer = math.Round(v.odo)
		if v.rng.Intn(20) == 0 {
			v.cellID = 10000 + v.rng.Int63n(50000) // handover
		}
		s.MCC, s.MNC, s.LAC, s.CellID = 510, 10, 1234, v.cellID // Telkomsel, Indonesia
	}
	if v.b.AlarmProb > 0 && v.rng.Float64() < v.b.AlarmProb {
		s.Alarm = Alarms[v.rng.Intn(len(Alarms))]
	}
	return s
}
