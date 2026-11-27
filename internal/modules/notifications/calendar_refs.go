package notifications

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/outbox"
)

// ConsumerCalendarDeleted clears notification calendar references.
const ConsumerCalendarDeleted = "notifications.calendar-deleted"

// CalendarConsumer subscribes to calendar.deleted.
func (s *Service) CalendarConsumer() outbox.Consumer {
	return outbox.Consumer{Name: ConsumerCalendarDeleted, Topics: []string{contracts.TopicCalendarDeleted}, Handler: s.HandleCalendarDeleted}
}

// HandleCalendarDeleted sets notifications.calendar_id to NULL for the deleted
// calendar (upstream fk_notification_calendar_calendarid ON DELETE SET NULL). Idempotent: a replay matches no rows.
func (s *Service) HandleCalendarDeleted(ctx context.Context, env eventbus.Envelope) error {
	var p contracts.CalendarDeleted
	if err := env.Decode(&p); err != nil {
		return outbox.Permanent(fmt.Errorf("notifications: decode calendar.deleted: %w", err))
	}
	tenant := env.Tenant()
	if tenant == uuid.Nil || p.CalendarID == uuid.Nil {
		return outbox.Permanent(fmt.Errorf("notifications: invalid calendar.deleted payload"))
	}
	return s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE notifications SET calendar_id = NULL, updated_at = now() WHERE tenant_id = $1 AND calendar_id = $2`,
			tenant, p.CalendarID)
		return err
	})
}
