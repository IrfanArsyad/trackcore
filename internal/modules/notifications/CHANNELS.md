# Notification channel inventory (TC-15-007)

Baseline: Traccar v6.17.0, commit `45ae7321fe56688ca26f2f5b62e6dbb7a4737562`,
`src/main/java/org/traccar/notificators/*`, `notification/NotificatorManager.NOTIFICATORS_ALL`
(9 notificators) and `sms/*` (HttpSmsClient, SnsSmsClient).

| Upstream key | Upstream class | TrackCore channel | Status | Configuration / notes |
|---|---|---|---|---|
| `web` | NotificatorWeb | `web` | implemented | `notification.web` live bus (`contracts.WebNotification`). |
| `mail` | NotificatorMail | `mail` | implemented | `notifications.smtp.*` (core config). Implicit TLS or mandatory STARTTLS, AUTH PLAIN only over TLS, multipart text+HTML, attachments; also `contracts.Mailer`. |
| `sms` | NotificatorSms + HttpSmsClient | `sms` | implemented | `notifications.sms.*` (core config): `{phone}`/`{message}` template with upstream escaping rules. Also `contracts.SMSSender`. |
| `sms` | NotificatorSms + SnsSmsClient | `sms` | implemented | Settings `sms.aws.access`, `sms.aws.secret`, `sms.aws.region` (+ `sms.aws.endpoint`). SNS `Publish` with `AWS.SNS.SMS.SenderID=SNS`, `AWS.SNS.SMS.SMSType=Transactional`, hand-written SigV4 (verified against AWS test vectors). Used when the HTTP gateway is not configured (upstream selects by configuration). |
| `telegram` | NotificatorTelegram | `telegram` | implemented | `notifications.telegram.*` (core config) + setting `notificator.telegram.proxy.url` (explicit HTTP proxy, credentials in URL; proxy host subject to the egress policy). Chat id from user attribute `telegramChatId`, `telegramSendLocation` per user. |
| `firebase` | NotificatorFirebase | `firebase` | implemented | Settings `notificator.firebase.serviceAccount` (service-account JSON), `notificator.firebase.mode` (`""`/`data`/`direct`), `notificator.firebase.url` (FCM base, default `https://fcm.googleapis.com`). FCM HTTP v1: RS256 JWT bearer assertion → OAuth token (`token_uri`, cached until expiry), one `messages:send` per token from user attribute `notificationTokens`; Android/APNs sound + high priority, data `eventId`/`event`/`position` per mode. Divergence: v1 has no multicast and no FID addressing (all tokens sent as registration tokens); invalid/unregistered tokens are dead-lettered but not removed from the user (identity owns user attributes). |
| `traccar` | NotificatorTraccar | `traccar` | implemented | Settings `notificator.traccar.key`, `notificator.traccar.url` (default `https://www.traccar.org/push/`). Body `{type:"manager", registration_ids, notification{title,body,sound}, priority}`, header `Authorization: key=<key>`; per-token `responses` evaluated (all invalid ⇒ permanent). Same token-cleanup divergence as firebase. |
| `pushover` | NotificatorPushover | `pushover` | implemented | Settings `notificator.pushover.token`, `notificator.pushover.user` (fallback user key), `notificator.pushover.url`. User attributes `pushoverUserKey`, `pushoverDeviceNames` (normalized like upstream). |
| `whatsapp` | NotificatorWhatsapp | `whatsapp` | implemented | Settings `notificator.whatsapp.token`, `.phoneNumberId`, `.templateName`, `.templateLanguage`, `.url` (default `https://graph.facebook.com/v22.0`). Template message with the digest as single body parameter, `Authorization: Bearer`; recipient = user phone. |
| `command` | NotificatorCommand | `command` | implemented | Saved command (`commandId`) via commands module (`Deps.Commands`). |
| — | — | `push` | implemented (TrackCore) | Web Push RFC 8030/8291 + VAPID RFC 8292 (`notifications.webPush.*`). |
| — | — | `webhook` | implemented (TrackCore) | Signed JSON POST (`X-TrackCore-Signature: t=,v1=`) with the rule secret `attributes.webhookSecret` or the global `notifications.webhook.signingSecret` (one is required; never unsigned), SSRF egress policy, timeouts. |

Channel availability = listed (`notifications.channels` core config **or** setting
`notificator.types`, upstream name) **and** configured. `GET /notifications/channels`
reports `enabled`, `configured`, `implemented` — never secret values.
All outbound traffic goes through `egress.Policy` (dial-time IP check, redirect re-validation).

Evidence: `channels_test.go`, `notifiers_test.go` (`TestSigV4Vectors`, `TestSNSPublish`,
`TestPushoverWhatsAppTraccar`, `TestFirebaseFCMv1`, `TestTelegramProxy`,
`TestSettingsChannelsEndToEnd`), `service_test.go`.
