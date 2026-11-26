package trips

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

func (s segment) trip(version int) contracts.Trip {
	return contracts.Trip{ID: s.ID, DeviceID: s.DeviceID, StartTime: s.Start.Fix, EndTime: s.End.Fix,
		StartPositionID: s.Start.ID, EndPositionID: s.End.ID, StartLat: s.Start.Lat, StartLon: s.Start.Lon,
		EndLat: s.End.Lat, EndLon: s.End.Lon, StartAddress: s.Start.Address, EndAddress: s.End.Address,
		Distance: s.Distance, AverageSpeed: s.AvgSpeed, MaxSpeed: s.MaxSpeed, Duration: s.Duration,
		SpentFuel: s.SpentFuel, StartOdometer: s.StartOdo, EndOdometer: s.EndOdo, EngineHours: s.EngineHours,
		DriverUniqueID: s.Driver, Version: version, Open: s.Open}
}

func (s segment) stop(version int) contracts.Stop {
	return contracts.Stop{ID: s.ID, DeviceID: s.DeviceID, StartTime: s.Start.Fix, EndTime: s.End.Fix,
		PositionID: s.Start.ID, Latitude: s.Start.Lat, Longitude: s.Start.Lon, Address: s.Start.Address,
		Duration: s.Duration, EngineHours: s.EngineHours, Idle: s.Idle, SpentFuel: s.SpentFuel,
		StartOdometer: s.StartOdo, EndOdometer: s.EndOdo, Version: version, Open: s.Open}
}

// fingerprint is a stable digest of the segment content, used to detect
// whether a recomputation changed the materialized output.
func (s segment) fingerprint() string {
	c := s
	c.Open = false
	b, _ := json.Marshal(c)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// overlaps reports whether the segment intersects [from, to).
func (s segment) overlaps(from, to time.Time) bool {
	return s.Start.Fix.Before(to) && !s.End.Fix.Before(from)
}

// Summary aggregates trips and stops of one device (TC-09-007).
type Summary struct {
	DeviceID        uuid.UUID `json:"deviceId"`
	From            time.Time `json:"from"`
	To              time.Time `json:"to"`
	Distance        float64   `json:"distance"`     // metres
	AverageSpeed    float64   `json:"averageSpeed"` // m/s over driving time
	MaxSpeed        float64   `json:"maxSpeed"`     // m/s
	EngineHours     int64     `json:"engineHours"`  // seconds (trips + stops)
	SpentFuel       float64   `json:"spentFuel"`
	StartOdometer   float64   `json:"startOdometer"`
	EndOdometer     float64   `json:"endOdometer"`
	Trips           int       `json:"trips"`
	Stops           int       `json:"stops"`
	DrivingDuration int64     `json:"drivingDuration"` // seconds
	StopDuration    int64     `json:"stopDuration"`    // seconds
	IdleDuration    int64     `json:"idleDuration"`    // seconds of ignition-on while stopped
	Version         int       `json:"version"`
}

func summarize(device uuid.UUID, from, to time.Time, trips []contracts.Trip, stops []contracts.Stop) Summary {
	s := Summary{DeviceID: device, From: from, To: to, Trips: len(trips), Stops: len(stops)}
	first, last := time.Time{}, time.Time{}
	odo := func(t time.Time, start, end float64) {
		if first.IsZero() || t.Before(first) {
			first, s.StartOdometer = t, start
		}
		if last.IsZero() || !t.Before(last) {
			last, s.EndOdometer = t, end
		}
	}
	for _, t := range trips {
		s.Distance += t.Distance
		s.DrivingDuration += t.Duration
		s.EngineHours += t.EngineHours
		s.SpentFuel += t.SpentFuel
		if t.MaxSpeed > s.MaxSpeed {
			s.MaxSpeed = t.MaxSpeed
		}
		if t.Version > s.Version {
			s.Version = t.Version
		}
		odo(t.StartTime, t.StartOdometer, t.EndOdometer)
	}
	for _, st := range stops {
		s.StopDuration += st.Duration
		s.EngineHours += st.EngineHours
		s.IdleDuration += st.EngineHours
		s.SpentFuel += st.SpentFuel
		if st.Version > s.Version {
			s.Version = st.Version
		}
		odo(st.StartTime, st.StartOdometer, st.EndOdometer)
	}
	if s.DrivingDuration > 0 {
		s.AverageSpeed = s.Distance / float64(s.DrivingDuration)
	}
	return s
}
