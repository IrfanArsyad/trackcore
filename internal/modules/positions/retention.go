package positions

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/database"
)

// Retention partition maintenance (TC-06-010).
//
// positions is RANGE partitioned by fix_time (UTC) into monthly partitions
// positions_pYYYYMM, created by the SECURITY DEFINER function
// ensure_positions_partition(ts). The maintenance job:
//   - pre-creates the current and the next FuturePartitions months so the
//     ingest path normally never performs DDL;
//   - when tracking.retentionDays > 0, drops every partition whose whole
//     range ends at or before now - retentionDays (0 = keep forever).
//
// Dropping a partition is O(1) and avoids the bloat of bulk DELETEs. The
// ingest path also refuses positions older than the retention window so
// a dropped month is not re-created by late data.

// FuturePartitions is the number of months created ahead of now.
const FuturePartitions = 2

// MaintenanceReport describes one maintenance run.
type MaintenanceReport struct {
	Ensured []string  `json:"ensured"`
	Dropped []string  `json:"dropped"`
	Cutoff  time.Time `json:"cutoff,omitempty"`
}

// MaintainPartitions runs partition maintenance once.
func (s *Service) MaintainPartitions(ctx context.Context) (MaintenanceReport, error) {
	var rep MaintenanceReport
	now := s.d.Now().UTC()
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
		for i := 0; i <= FuturePartitions; i++ {
			name, err := s.repo.ensurePartition(ctx, tx, month.AddDate(0, i, 0))
			if err != nil {
				return fmt.Errorf("positions: ensure partition: %w", err)
			}
			rep.Ensured = append(rep.Ensured, name)
		}
		if days := s.d.Tracking.RetentionDays; days > 0 {
			rep.Cutoff = now.AddDate(0, 0, -days)
			dropped, err := s.repo.dropBefore(ctx, tx, rep.Cutoff)
			if err != nil {
				return fmt.Errorf("positions: drop partitions: %w", err)
			}
			rep.Dropped = dropped
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	if len(rep.Dropped) > 0 {
		s.forgetPartitions()
		s.d.Log.Info("position partitions dropped by retention", "partitions", rep.Dropped, "cutoff", rep.Cutoff)
	}
	return rep, nil
}

// Partitions lists the current monthly partitions.
func (s *Service) Partitions(ctx context.Context) ([]Partition, error) {
	var out []Partition
	err := s.d.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		out, err = s.repo.partitions(ctx, tx)
		return err
	})
	return out, err
}
