# notifications — wiring (TC-15)

```go
notif := notifications.New(notifications.Deps{
    DB: db, Access: identity.Access(), Directory: devices.Directory(), Users: identity.Users(),
    Calendars: calendars.Evaluator(),                 // nil ⇒ calendar filter treated as always active
    Positions: positions.Reader(), Geofences: geofences.Reader(), // optional template context
    Maintenance: maintenance.Reader(), Drivers: drivers.Reader(),  // optional template context
    Settings: admin.Settings(),                       // contracts.Settings: upstream notificator keys (see below)
    Commands: func(ctx context.Context, t, saved, dev uuid.UUID, key string) error {
        _, err := commandsMod.Service.SendSavedCommand(ctx, t, saved, dev, key); return err
    },                                                // optional "command" channel
    Bus: bus, Egress: egressPolicy, Config: cfg.Notifications, WebURL: cfg.Server.PublicURL,
    Metrics: m, Log: log,
})
registry.MustRegister(notif)
// contracts implemented by this module:
reportsDeps.Mailer = notif.Mailer()   // contracts.Mailer (SMTP)
commandsDeps.SMS   = notif.SMS()      // contracts.SMSSender (HTTP SMS gateway)
```

Capabilities (providers.go): `Routes`, `Consumers` (`notifications.events` on `event.created`,
Link handlers implement `Link`, `Unlink`, `List` and `ListOwners` (owners of a property, for
`GET /permissions?propertyType=&propertyId=`).
partition = device), `Jobs` (`notifications.retry` every 10 s, `notifications.purge` hourly),
`Links` (device→notification, group→notification). User→notification links are identity's
user links (`auth.Access` `ObjNotification`, `GrantOwner` on create).

Routes (`/api/v1`): GET/POST `/notifications`, GET/PUT/DELETE `/notifications/{id}`,
GET `/notifications/types`, GET `/notifications/channels`, POST `/notifications/test`
`{channel?, webhookUrl?}`, GET `/notifications/deliveries?notificationId=&eventId=&status=&channel=`
(items carry `userName`/`userEmail` of the recipient user, resolved per page from the caller's tenant
`UserDirectory`; a web delivery's `recipient` is the user id; test sends have `eventType: "test"`),
GET `/notifications/templates`, GET/PUT/DELETE `/notifications/templates/{type}/{lang}`
(PUT/DELETE tenant admin; DELETE = reset, extension of the route plan),
POST/DELETE `/notifications/push/subscribe`. Add these to `contracts/openapi.json`.

Rule model: `{type, always, description, calendarId, channels[], commandId, attributes}`;
`attributes.alarms` (comma string or array, required for `alarm`), `attributes.geofenceIds`,
`attributes.webhookUrl` (webhook channel), `attributes.priority` (high-urgency push).

Semantics (port of `database/NotificationManager`): rules match by type and device (direct
link, any ancestor group, or `always`); alarm rules need a matching subtype; optional geofence
filter; calendar via `CalendarEvaluator` (errors → consumer retry). Recipients =
`LinkedUsers(notification)` ∩ `UsersForDevice(device)`, excluding disabled users. Events older
than 15 min are skipped (`notificator.timeThreshold`). Webhook and command channels are
per rule, other channels per recipient (push: per subscription).

Delivery ledger: `queued → sent | failed (backoff = outbox.Backoff, max 1 h) → dead` after
`notifications.maxAttempts`; permanent errors (4xx, SMTP 5xx, invalid address, push 404/410,
egress-blocked URL) are dead immediately. Idempotent per `(event, rule, channel, recipient)`;
crashed sends are recovered after a 2-minute lease. History retention 30 days.

Templates: embedded `templates/en.tmpl`, `templates/id.tmpl` (all `contracts.EventTypes` +
`test`; alarm subtype names for all `contracts.AlarmTypes` in `i18n.go`); tenant overrides
for `<type>` or `alarm.<subtype>` × `en|id`, validated by compile + sample render, bounded
output. Subject/digest use text/template, body html/template (escaped). Recipient language
from `preferences.language` / `attributes.language`, timezone and speed unit from preferences.

Webhook signing: the channel is always available (URL is per rule). Each rule signs with
`attributes.webhookSecret` (16-256 chars) when set, otherwise with the global
`notifications.webhook.signingSecret`; a rule with neither is rejected (422). The per-rule
secret is masked as `********` in every API response and template context; sending the
mask back on update keeps the stored secret. `POST /notifications/test` decodes its optional
body whatever the framing (Content-Length or chunked).

Channel inventory and upstream parity: see `CHANNELS.md`.

## Admin server settings (`Deps.Settings`, `contracts.Settings`)
Read at send time (no restart). Keys mirror upstream config names; `*.url`/`endpoint`
are TrackCore extensions. **Secret** keys must be write-only / redacted in the admin
settings schema and API output (`notifications.SettingKeys` maps key → secret flag).

| Key | Secret | Purpose |
|---|---|---|
| `notificator.types` | no | extra enabled channels (comma list), e.g. `pushover,firebase` |
| `notificator.pushover.token` | yes | Pushover application token |
| `notificator.pushover.user` | no | default user key (user attr `pushoverUserKey` wins) |
| `notificator.pushover.url` | no | API URL (default `https://api.pushover.net/1/messages.json`) |
| `notificator.firebase.serviceAccount` | yes | service-account JSON (string or object) |
| `notificator.firebase.mode` | no | `""` (notification+data), `data`, `direct` |
| `notificator.firebase.url` | no | FCM base URL (default `https://fcm.googleapis.com`) |
| `notificator.traccar.key` | yes | Traccar push relay key |
| `notificator.traccar.url` | no | relay URL (default `https://www.traccar.org/push/`) |
| `notificator.whatsapp.token` | yes | WhatsApp Cloud API token |
| `notificator.whatsapp.phoneNumberId` | no | sender phone number id |
| `notificator.whatsapp.templateName` | no | approved template |
| `notificator.whatsapp.templateLanguage` | no | template language code (default `en`) |
| `notificator.whatsapp.url` | no | Graph API base (default `https://graph.facebook.com/v22.0`) |
| `notificator.telegram.proxy.url` | yes | explicit HTTP proxy (may embed credentials) |
| `sms.aws.access` | no | AWS access key id (SNS SMS) |
| `sms.aws.secret` | yes | AWS secret access key |
| `sms.aws.region` | no | AWS region |
| `sms.aws.endpoint` | no | SNS endpoint override (default `https://sns.<region>.amazonaws.com/`) |

User attributes used (identity-owned): `telegramChatId`, `telegramSendLocation`,
`pushoverUserKey`, `pushoverDeviceNames`, `notificationTokens` (firebase/traccar).

## Task → tests
| Task | Tests |
|---|---|
| TC-15-001 CRUD, subtype, device/group selection | `TestRuleCRUDValidationPermissions`, `TestEventMatchingRecipientsAndChannels` |
| TC-15-002 templates & localization | `TestDefaultTemplatesCoverEveryTypeAndLanguage`, `TestAlarmSubtypeNames`, `TestOverridesPrecedenceAndEscaping`, `TestTemplateValidation`, `TestFormatting`, `TestTestNotificationAndTemplatesAPI` |
| TC-15-003 web & push | `TestEventMatchingRecipientsAndChannels` (web), `TestWebPush`, `TestPushSubscriptionAndDelivery`; UI: toast + header list of recent web notifications (`web/src/modules/notifications/inbox.ts`, `NotificationBell.vue`, upstream web EventsDrawer: client-side, per tab/user, max 50, unread count; `inbox.spec.ts`, `e2e/notifications.spec.ts`) |
| TC-15-004 SMTP | `TestSMTPStartTLSAuthMultipartAttachments`, `TestSMTPImplicitTLSAndFailClosed` |
| TC-15-005 Telegram | `TestTelegram` |
| TC-15-006 SMS | `TestHTTPSMS`, `TestEventMatchingRecipientsAndChannels` |
| TC-15-007 channel inventory | `CHANNELS.md`, `TestCommandChannel`, `TestSigV4Vectors`, `TestSNSPublish`, `TestPushoverWhatsAppTraccar`, `TestFirebaseFCMv1`, `TestTelegramProxy`, `TestSettingsChannelsEndToEnd` |
| TC-15-008 webhook signing & SSRF | `TestWebhookSigningAndSSRF`, `TestRuleCRUDValidationPermissions` (SSRF URL rejected) |
| TC-15-009 retry/backoff/history | `TestRetryBackoffAndDeadLetter`, `TestConsumerAndHTTP` |
| TC-15-010 test notification & calendar | `TestTestNotificationAndTemplatesAPI`, `TestEventMatchingRecipientsAndChannels` (calendar inactive/failing) |
