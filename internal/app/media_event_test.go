package app

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/modules/foundation"
	"trackcore/internal/modules/media"
	"trackcore/internal/modules/notifications"
	"trackcore/internal/testutil/pgtest"
)

// End to end through the assembled modules: device media ingestion emits a
// persisted "media" event (upstream Event.TYPE_MEDIA) whose event.created
// envelope reaches the notifications consumer through the durable outbox.
func TestDeviceMediaEmitsEventForNotifications(t *testing.T) {
	db := pgtest.New(t)
	a, err := Open(context.Background(), testConfig(t, db.DSN), quietLog(), foundation.Build{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx := context.Background()
	tenant := db.Tenant(t, "Media")
	var dev uuid.UUID
	if err := a.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO devices (tenant_id, unique_id, name) VALUES ($1,'media-e2e','Cam') RETURNING id`, tenant).Scan(&dev)
	}); err != nil {
		t.Fatal(err)
	}
	m, ok := a.Registry.Get("media")
	if !ok {
		t.Fatal("media module not registered")
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0}, bytes.Repeat([]byte{7}, 500)...)
	at := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	info, err := m.(*media.Module).Service.Ingest(ctx, contracts.DeviceRef{TenantID: tenant, DeviceID: dev, UniqueID: "media-e2e"},
		"", "front.jpg", bytes.NewReader(jpeg), nil, at)
	if err != nil {
		t.Fatal(err)
	}
	var typ, kind, file string
	var evTime time.Time
	var queued int
	if err := a.DB.ReadTx(ctx, database.System(), func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT type, event_time, attributes->>'media', attributes->>'file' FROM events
			WHERE tenant_id=$1 AND device_id=$2 AND attributes->>'mediaId'=$3`, tenant, dev, info.ID.String()).Scan(&typ, &evTime, &kind, &file); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE topic=$1 AND consumer=$2 AND tenant_id=$3`,
			contracts.TopicEventCreated, notifications.ConsumerName, tenant).Scan(&queued)
	}); err != nil {
		t.Fatal(err)
	}
	if typ != contracts.EventMedia || kind != "image" || file != "front.jpg" || !evTime.Equal(at) {
		t.Fatalf("media event: type=%s kind=%s file=%s time=%v", typ, kind, file, evTime)
	}
	if queued != 1 {
		t.Fatalf("event.created rows for %s: %d", notifications.ConsumerName, queued)
	}
}
