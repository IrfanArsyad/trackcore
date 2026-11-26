package telemetry

import (
	"context"

	"github.com/google/uuid"

	"trackcore/internal/core/contracts"
)

// EnricherName and EnricherOrder identify the calibration enricher.
const (
	EnricherName  = "telemetry.calibration"
	EnricherOrder = 100
)

// Enricher applies per-device calibrations inside the ingest pipeline
// (TC-11-006). It writes calibrated values to each calibration's target
// key and never removes or overwrites the raw source attribute. A broken
// calibration or an unavailable database never blocks ingestion: the
// position passes through unchanged and the problem is logged.
type Enricher struct{ s *Service }

var _ contracts.PositionEnricher = Enricher{}

// Enricher returns the contracts.PositionEnricher implementation.
func (s *Service) Enricher() Enricher { return Enricher{s} }

// Name implements contracts.PositionEnricher.
func (Enricher) Name() string { return EnricherName }

// Order implements contracts.PositionEnricher.
func (Enricher) Order() int { return EnricherOrder }

// Enrich implements contracts.PositionEnricher.
func (e Enricher) Enrich(ctx context.Context, dev contracts.DeviceRef, _ *contracts.Position, pos *contracts.Position) error {
	if pos == nil || dev.TenantID == uuid.Nil || dev.DeviceID == uuid.Nil {
		return nil
	}
	lctx, cancel := context.WithTimeout(ctx, e.s.d.EnrichTimeout)
	defer cancel()
	cals, err := e.s.deviceCalibrations(lctx, dev.TenantID, dev.DeviceID)
	if err != nil {
		e.s.d.Log.WarnContext(ctx, "telemetry calibration lookup failed; position not calibrated",
			"deviceId", dev.DeviceID, "err", err)
		return nil
	}
	if len(cals) == 0 {
		return nil
	}
	if pos.Attributes == nil {
		pos.Attributes = map[string]any{}
	}
	ApplyCalibrations(cals, pos.Attributes, func(c *Calibration, reason string) {
		e.s.d.Log.DebugContext(ctx, "telemetry calibration skipped", "deviceId", dev.DeviceID,
			"calibrationId", c.ID, "sourceKey", c.SourceKey, "reason", reason)
	})
	return nil
}

// ApplyCalibrations evaluates calibrations against attrs in order. Sources
// are read from the raw attributes captured before any calibration runs, so
// one calibration's output never feeds another and raw keys stay intact.
func ApplyCalibrations(cals []*Calibration, attrs map[string]any, skipped func(c *Calibration, reason string)) int {
	raw := make(map[string]any, len(cals))
	for _, c := range cals {
		if v, ok := attrs[c.SourceKey]; ok {
			raw[c.SourceKey] = v
		}
	}
	n := 0
	for _, c := range cals {
		if !c.Enabled || c.TargetKey == c.SourceKey || IsCoreField(c.TargetKey) {
			if skipped != nil {
				skipped(c, "invalid target")
			}
			continue
		}
		if _, isRaw := raw[c.TargetKey]; isRaw {
			// target collides with another calibration's raw source: keep raw data
			if skipped != nil {
				skipped(c, "target is a raw source attribute")
			}
			continue
		}
		v, ok := raw[c.SourceKey]
		if !ok {
			continue
		}
		x, ok := ToFloat(v)
		if !ok {
			if skipped != nil {
				skipped(c, "source not numeric")
			}
			continue
		}
		y, ok := c.Apply(x)
		if !ok {
			if skipped != nil {
				skipped(c, "calibration produced no finite value")
			}
			continue
		}
		attrs[c.TargetKey] = y
		n++
	}
	return n
}
