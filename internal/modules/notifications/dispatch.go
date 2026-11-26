package notifications

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/auth"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/outbox"
	"trackcore/internal/core/scheduler"
)

const (
	sendLease      = 2 * time.Minute
	sendTimeout    = 30 * time.Second
	maxRetryDelay  = time.Hour
	retryBatchSize = 100
)

// ConsumerName is the durable consumer turning events into deliveries.
const ConsumerName = "notifications.events"

// Consumer returns the event.created consumer.
func (s *Service) Consumer() outbox.Consumer {
	return outbox.Consumer{Name: ConsumerName, Topics: []string{contracts.TopicEventCreated}, Handler: s.handleEvent, Concurrency: 4}
}

// eventContext holds the per-event objects shared by all recipients.
type eventContext struct {
	ev       contracts.Event
	dev      contracts.DeviceInfo
	pos      *contracts.Position
	geofence *contracts.GeofenceInfo
	maint    *contracts.MaintenanceInfo
	driver   *contracts.DriverInfo
}

func (s *Service) handleEvent(ctx context.Context, env eventbus.Envelope) error {
	var ev contracts.Event
	if err := env.Decode(&ev); err != nil {
		return outbox.Permanent(fmt.Errorf("decode event: %w", err))
	}
	if ev.TenantID == uuid.Nil {
		ev.TenantID = env.Tenant()
	}
	if ev.ID == uuid.Nil {
		ev.ID, _ = uuid.Parse(env.ID)
	}
	if ev.TenantID == uuid.Nil || ev.DeviceID == uuid.Nil || ev.Type == "" {
		return outbox.Permanent(errors.New("event without tenant, device or type"))
	}
	_, err := s.ProcessEvent(ctx, ev)
	return err
}

// ProcessEvent matches rules for an event and creates + sends deliveries.
// It returns the number of deliveries created (replays create none).
func (s *Service) ProcessEvent(ctx context.Context, ev contracts.Event) (int, error) {
	if s.d.MaxEventAge > 0 && s.now().Sub(ev.EventTime) > s.d.MaxEventAge {
		s.d.Log.Debug("skipping notifications for old event", "event", ev.ID, "type", ev.Type)
		return 0, nil
	}
	dev, err := s.d.Directory.Get(ctx, ev.TenantID, ev.DeviceID)
	if err != nil {
		if errors.Is(err, httpx.ErrNotFound) || errors.Is(err, contracts.ErrUnknownDevice) || database.IsNoRows(err) {
			return 0, nil // device deleted meanwhile
		}
		return 0, err
	}
	var groups []uuid.UUID
	if dev.GroupID != nil {
		if groups, err = s.d.Directory.GroupAncestors(ctx, ev.TenantID, *dev.GroupID); err != nil {
			return 0, err
		}
	}
	var rules []*Notification
	err = s.d.DB.ReadTx(ctx, database.Tenant(ev.TenantID), func(tx pgx.Tx) error {
		rules, err = s.repo.matching(ctx, tx, ev.TenantID, ev.Type, ev.DeviceID, groups)
		return err
	})
	if err != nil {
		return 0, err
	}
	var active []*Notification
	for _, n := range rules {
		ok, err := s.ruleApplies(ctx, n, ev)
		if err != nil {
			return 0, err
		}
		if ok {
			active = append(active, n)
		}
	}
	if len(active) == 0 {
		return 0, nil
	}
	ec := &eventContext{ev: ev, dev: dev}
	s.enrich(ctx, ec)
	visible := map[uuid.UUID]bool{}
	if s.d.Users == nil {
		return 0, errors.New("notifications: user directory not configured")
	}
	users, err := s.d.Users.UsersForDevice(ctx, ev.TenantID, ev.DeviceID)
	if err != nil {
		return 0, err
	}
	for _, u := range users {
		visible[u.ID] = true
	}
	var pending []newDelivery
	for _, n := range active {
		linked, err := s.d.Users.LinkedUsers(ctx, ev.TenantID, string(auth.ObjNotification), n.ID)
		if err != nil {
			return 0, err
		}
		var recipients []contracts.UserInfo
		for _, u := range linked {
			if u.Disabled || !visible[u.ID] {
				continue
			}
			recipients = append(recipients, u)
		}
		ds, err := s.plan(ctx, ec, n, recipients)
		if err != nil {
			return 0, err
		}
		pending = append(pending, ds...)
	}
	created, err := s.createDeliveries(ctx, ev.TenantID, pending)
	if err != nil {
		return 0, err
	}
	for _, d := range created {
		s.attempt(ctx, d)
	}
	return len(created), nil
}

// ruleApplies ports NotificationManager's filters: alarm subtype list,
// geofence list and calendar schedule.
func (s *Service) ruleApplies(ctx context.Context, n *Notification, ev contracts.Event) (bool, error) {
	if ev.Type == contracts.EventAlarm {
		alarms, ok := n.Alarms()
		if !ok {
			return false, nil // upstream: alarm rules without "alarms" never match
		}
		evAlarms, _ := stringList(ev.Attributes["alarm"])
		match := false
		for _, a := range alarms {
			for _, e := range evAlarms {
				match = match || a == e
			}
		}
		if !match {
			return false, nil
		}
	}
	if ids, set, err := n.GeofenceIDs(); set {
		if err != nil {
			return false, nil
		}
		match := false
		for _, id := range ids {
			match = match || (ev.GeofenceID != nil && *ev.GeofenceID == id)
		}
		if !match {
			return false, nil
		}
	}
	if n.CalendarID != nil && s.d.Calendars != nil {
		ok, err := s.d.Calendars.Active(ctx, n.TenantID, n.CalendarID, ev.EventTime)
		if err != nil {
			return false, err
		}
		return ok, nil
	}
	return true, nil
}

// enrich loads optional template context; failures only degrade messages.
func (s *Service) enrich(ctx context.Context, ec *eventContext) {
	ev := ec.ev
	if ev.PositionID != nil && s.d.Positions != nil {
		if p, err := s.d.Positions.Get(ctx, ev.TenantID, *ev.PositionID); err == nil {
			ec.pos = &p
		}
	}
	if ev.GeofenceID != nil && s.d.Geofences != nil {
		if gs, err := s.d.Geofences.GetMany(ctx, ev.TenantID, []uuid.UUID{*ev.GeofenceID}); err == nil && len(gs) > 0 {
			ec.geofence = &gs[0]
		}
	}
	if ev.MaintenanceID != nil && s.d.Maintenance != nil {
		if ms, err := s.d.Maintenance.GetMany(ctx, ev.TenantID, []uuid.UUID{*ev.MaintenanceID}); err == nil && len(ms) > 0 {
			ec.maint = &ms[0]
		}
	}
	uid, _ := ev.Attributes["driverUniqueId"].(string)
	if uid == "" && ec.pos != nil {
		uid, _ = ec.pos.Attributes["driverUniqueId"].(string)
	}
	if uid != "" && s.d.Drivers != nil {
		if d, err := s.d.Drivers.ByUniqueID(ctx, ev.TenantID, uid); err == nil && d != nil {
			ec.driver = d
		}
	}
}

// data builds the template data for one recipient (zero user = system).
func (s *Service) data(ec *eventContext, n *Notification, u contracts.UserInfo) *TemplateData {
	lang := userLanguage(u, s.d.Config.DefaultLanguage)
	loc, tz := userLocation(u)
	d := &TemplateData{Event: ec.ev, Device: ec.dev, Position: ec.pos, Geofence: ec.geofence, Maintenance: ec.maint,
		Driver: ec.driver, User: u, Notification: redacted(n), Language: lang, Timezone: tz, WebURL: s.d.WebURL,
		Time: formatTime(ec.ev.EventTime, loc)}
	if d.Event.Attributes == nil {
		d.Event.Attributes = map[string]any{}
	}
	if ec.dev.LastUpdate != nil {
		d.LastUpdate = formatTime(*ec.dev.LastUpdate, loc)
	} else {
		d.LastUpdate = d.Time
	}
	if a, _ := ec.ev.Attributes["alarm"].(string); a != "" {
		d.Alarm = AlarmName(a, lang)
	}
	if ec.geofence != nil {
		d.GeofenceName = ec.geofence.Name
	}
	if ec.maint != nil {
		d.MaintenanceName = ec.maint.Name
	} else if name, _ := ec.ev.Attributes["maintenanceName"].(string); name != "" {
		d.MaintenanceName = name
	}
	if ec.driver != nil {
		d.DriverName = ec.driver.Name
	} else if uid, _ := ec.ev.Attributes["driverUniqueId"].(string); uid != "" {
		d.DriverName = uid
	}
	if ec.pos != nil {
		d.Speed = formatSpeed(ec.pos.Speed, userSpeedUnit(u))
		if ec.pos.Address != nil && *ec.pos.Address != "" {
			d.Point = *ec.pos.Address
		} else {
			d.Point = fmt.Sprintf("%.5f°, %.5f°", ec.pos.Latitude, ec.pos.Longitude)
		}
	} else if v, ok := ec.ev.Attributes["speed"].(float64); ok {
		d.Speed = formatSpeed(v, userSpeedUnit(u))
	}
	if s.d.WebURL != "" && ec.ev.ID != uuid.Nil {
		d.Link = s.d.WebURL + "/event/" + ec.ev.ID.String()
	}
	return d
}

func hashKey(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:12])
}

// webhookBody is the JSON delivered to webhooks.
type webhookBody struct {
	EventID        uuid.UUID               `json:"eventId"`
	Type           string                  `json:"type"`
	TenantID       uuid.UUID               `json:"tenantId"`
	NotificationID *uuid.UUID              `json:"notificationId,omitempty"`
	Event          contracts.Event         `json:"event"`
	Device         webhookDevice           `json:"device"`
	Position       *webhookPosition        `json:"position,omitempty"`
	Message        map[string]string       `json:"message"`
	Geofence       *contracts.GeofenceInfo `json:"geofence,omitempty"`
}

type webhookDevice struct {
	ID       uuid.UUID `json:"id"`
	UniqueID string    `json:"uniqueId"`
	Name     string    `json:"name"`
}

type webhookPosition struct {
	ID        int64     `json:"id"`
	FixTime   time.Time `json:"fixTime"`
	Latitude  float64   `json:"latitude"`
	Longitude float64   `json:"longitude"`
	Speed     float64   `json:"speed"`
	Course    float64   `json:"course"`
	Valid     bool      `json:"valid"`
	Address   *string   `json:"address,omitempty"`
}

// plan renders and expands one rule into per-channel deliveries.
func (s *Service) plan(ctx context.Context, ec *eventContext, n *Notification, users []contracts.UserInfo) ([]newDelivery, error) {
	var out []newDelivery
	base := func(channel, recipientKey, recipient string, user *uuid.UUID, msg Message) newDelivery {
		nid, eid, did := n.ID, ec.ev.ID, ec.dev.ID
		nd := newDelivery{DedupeKey: fmt.Sprintf("%s:%s:%s:%s", ec.ev.ID, n.ID, channel, recipientKey), NotificationID: &nid,
			EventID: &eid, EventType: ec.ev.Type, DeviceID: &did, UserID: user, Channel: channel, Recipient: recipient,
			Payload: payload{Subject: msg.Subject, Digest: msg.Digest, Body: msg.Body, Priority: n.Priority()}}
		if ec.pos != nil {
			nd.Payload.HasPosition = true
			nd.Payload.Latitude, nd.Payload.Longitude = ec.pos.Latitude, ec.pos.Longitude
			nd.Payload.Course, nd.Payload.Accuracy = ec.pos.Course, ec.pos.Accuracy
		}
		if channel == ChannelFirebase {
			if b, err := json.Marshal(ec.ev); err == nil {
				nd.Payload.EventJSON = string(b)
			}
			if ec.pos != nil {
				if b, err := json.Marshal(ec.pos); err == nil {
					nd.Payload.PositionJSON = string(b)
				}
			}
		}
		return nd
	}
	for _, ch := range n.Channels {
		switch ch {
		case ChannelWebhook:
			msg, err := s.render.Render(n.TenantID, s.data(ec, n, contracts.UserInfo{}))
			if err != nil {
				return nil, fmt.Errorf("render %s: %w", ec.ev.Type, err)
			}
			u := n.WebhookURL()
			nd := base(ch, hashKey(u), u, nil, msg)
			wb := webhookBody{EventID: ec.ev.ID, Type: ec.ev.Type, TenantID: n.TenantID, NotificationID: nd.NotificationID,
				Event: ec.ev, Device: webhookDevice{ID: ec.dev.ID, UniqueID: ec.dev.UniqueID, Name: ec.dev.Name},
				Message: map[string]string{"subject": msg.Subject, "digest": msg.Digest}, Geofence: ec.geofence}
			if ec.pos != nil {
				p := ec.pos
				wb.Position = &webhookPosition{ID: p.ID, FixTime: p.FixTime, Latitude: p.Latitude, Longitude: p.Longitude,
					Speed: p.Speed, Course: p.Course, Valid: p.Valid, Address: p.Address}
			}
			nd.Payload.Webhook, _ = json.Marshal(wb)
			nd.Payload.Body = ""
			out = append(out, nd)
		case ChannelCommand:
			if n.CommandID == nil {
				continue
			}
			nd := base(ch, n.CommandID.String(), n.CommandID.String(), nil, Message{Subject: ec.ev.Type})
			nd.Payload.CommandID = n.CommandID
			out = append(out, nd)
		default:
			for _, u := range users {
				msg, err := s.render.Render(n.TenantID, s.data(ec, n, u))
				if err != nil {
					return nil, fmt.Errorf("render %s: %w", ec.ev.Type, err)
				}
				uid := u.ID
				ds, err := s.userDeliveries(ctx, n.TenantID, ch, u, msg)
				if err != nil {
					return nil, err
				}
				for _, r := range ds {
					nd := base(ch, r.key, r.recipient, &uid, msg)
					nd.Payload.SendLocation = r.sendLocation
					nd.Payload.Devices, nd.Payload.Tokens = r.devices, r.tokens
					if ch != ChannelMail {
						nd.Payload.Body = "" // only mail uses HTML
					}
					if ch == ChannelPush && s.d.WebURL != "" {
						nd.Payload.URL = s.d.WebURL + "/event/" + ec.ev.ID.String()
					}
					out = append(out, nd)
				}
			}
		}
	}
	return out, nil
}

type userTarget struct {
	key, recipient string
	sendLocation   bool
	devices        string
	tokens         []string
}

// userDeliveries resolves the channel address(es) of a user; users without
// an address for the channel are skipped (upstream behaviour).
func (s *Service) userDeliveries(ctx context.Context, tenant uuid.UUID, ch string, u contracts.UserInfo, _ Message) ([]userTarget, error) {
	switch ch {
	case ChannelWeb:
		return []userTarget{{key: u.ID.String(), recipient: u.ID.String()}}, nil
	case ChannelMail:
		if strings.TrimSpace(u.Email) == "" {
			return nil, nil
		}
		return []userTarget{{key: u.ID.String(), recipient: strings.TrimSpace(u.Email)}}, nil
	case ChannelSMS:
		p, ok := NormalizePhone(u.Phone)
		if !ok {
			return nil, nil
		}
		return []userTarget{{key: u.ID.String(), recipient: p}}, nil
	case ChannelPushover:
		key := attrString(u.Attributes, "pushoverUserKey")
		if key == "" {
			key = s.set.str(ctx, KeyPushoverUser)
		}
		if key == "" {
			return nil, nil
		}
		return []userTarget{{key: u.ID.String(), recipient: key, devices: normalizeDeviceNames(attrString(u.Attributes, "pushoverDeviceNames"))}}, nil
	case ChannelFirebase:
		var out []userTarget
		for _, tok := range splitTokens(attrString(u.Attributes, "notificationTokens")) {
			out = append(out, userTarget{key: hashKey(tok), recipient: tok})
		}
		return out, nil
	case ChannelTraccar:
		toks := splitTokens(attrString(u.Attributes, "notificationTokens"))
		if len(toks) == 0 {
			return nil, nil
		}
		return []userTarget{{key: u.ID.String(), recipient: u.ID.String(), tokens: toks}}, nil
	case ChannelWhatsapp:
		p, ok := NormalizePhone(u.Phone)
		if !ok {
			return nil, nil
		}
		return []userTarget{{key: u.ID.String(), recipient: strings.TrimPrefix(p, "+")}}, nil
	case ChannelTelegram:
		chat := s.telegram.ChatID(u)
		if chat == "" {
			return nil, nil
		}
		return []userTarget{{key: u.ID.String(), recipient: chat, sendLocation: s.telegram.SendLocation(u)}}, nil
	case ChannelPush:
		var subs []PushSubscription
		err := s.d.DB.ReadTx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
			var err error
			subs, err = s.repo.subscriptions(ctx, tx, tenant, u.ID)
			return err
		})
		if err != nil {
			return nil, err
		}
		out := make([]userTarget, 0, len(subs))
		for _, sub := range subs {
			out = append(out, userTarget{key: sub.ID.String(), recipient: sub.ID.String()})
		}
		return out, nil
	}
	return nil, nil
}

func (s *Service) createDeliveries(ctx context.Context, tenant uuid.UUID, ds []newDelivery) ([]*Delivery, error) {
	if len(ds) == 0 {
		return nil, nil
	}
	var out []*Delivery
	lease := s.now().Add(sendLease)
	err := s.d.DB.Tx(ctx, database.Tenant(tenant), func(tx pgx.Tx) error {
		out = out[:0]
		for _, nd := range ds {
			d, err := s.repo.insertDelivery(ctx, tx, tenant, nd, s.d.Config.MaxAttempts, lease)
			if err != nil {
				return err
			}
			if d != nil {
				out = append(out, d)
			}
		}
		return nil
	})
	return out, err
}

// send performs one delivery attempt.
func (s *Service) send(ctx context.Context, d *Delivery) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	p := d.payload
	switch d.Channel {
	case ChannelWeb:
		if s.d.Bus == nil {
			return 0, &sendError{Err: errors.New("live bus not configured"), Permanent: true}
		}
		uid, _ := uuid.Parse(d.Recipient)
		wn := contracts.WebNotification{UserID: uid, Type: d.EventType, Title: p.Subject, Message: p.Digest}
		if d.EventID != nil {
			wn.EventID = *d.EventID
		}
		if d.DeviceID != nil {
			wn.DeviceID = *d.DeviceID
		}
		env, err := eventbus.New(contracts.TopicNotificationWeb, 1, d.tenant, s.now(), wn)
		if err != nil {
			return 0, &sendError{Err: err, Permanent: true}
		}
		s.d.Bus.Publish(env)
		return 0, nil
	case ChannelMail:
		err := s.mailer.SendMail(ctx, contracts.Mail{To: []string{d.Recipient}, Subject: p.Subject, Text: p.Digest, HTML: p.Body})
		var se *smtpError
		if errors.As(err, &se) && se.Permanent() {
			return 0, &sendError{Err: err, Permanent: true}
		}
		return 0, err
	case ChannelSMS:
		return s.sendSMS(ctx, d.Recipient, p.Digest)
	case ChannelPushover:
		return s.pushover.send(ctx, orDefault(s.set.str(ctx, KeyPushoverURL), defaultPushoverURL), s.set.str(ctx, KeyPushoverToken),
			d.Recipient, p.Devices, p.Subject, p.Digest)
	case ChannelFirebase:
		eid := ""
		if d.EventID != nil {
			eid = d.EventID.String()
		}
		return s.firebase.send(ctx, s.set.str(ctx, KeyFirebaseAccount), s.set.str(ctx, KeyFirebaseMode), s.set.str(ctx, KeyFirebaseURL),
			d.Recipient, p, eid)
	case ChannelTraccar:
		return s.traccar.send(ctx, s.set.str(ctx, KeyTraccarURL), s.set.str(ctx, KeyTraccarKey), p.Tokens, p)
	case ChannelWhatsapp:
		lang := s.set.str(ctx, KeyWhatsappLanguage)
		if lang == "" {
			lang = "en"
		}
		return s.whatsapp.send(ctx, s.set.str(ctx, KeyWhatsappURL), s.set.str(ctx, KeyWhatsappToken), s.set.str(ctx, KeyWhatsappPhoneID),
			s.set.str(ctx, KeyWhatsappTemplate), lang, d.Recipient, p.Digest)
	case ChannelTelegram:
		return s.telegram.Send(ctx, d.Recipient, p.Digest, p)
	case ChannelPush:
		id, err := uuid.Parse(d.Recipient)
		if err != nil {
			return 0, &sendError{Err: errors.New("invalid subscription reference"), Permanent: true}
		}
		var sub *PushSubscription
		err = s.d.DB.ReadTx(ctx, database.Tenant(d.tenant), func(tx pgx.Tx) error {
			sub, err = s.repo.subscription(ctx, tx, d.tenant, id)
			return err
		})
		if database.IsNoRows(err) {
			return 0, &sendError{Err: errors.New("subscription removed"), Permanent: true}
		}
		if err != nil {
			return 0, err
		}
		m := pushMessage{Title: p.Subject, Body: p.Digest, Type: d.EventType, URL: p.URL}
		if d.EventID != nil {
			m.EventID = d.EventID.String()
		}
		if d.DeviceID != nil {
			m.DeviceID = d.DeviceID.String()
		}
		status, err := s.push.Send(ctx, *sub, m, p.Priority)
		if errors.Is(err, errGone) {
			_ = s.d.DB.Tx(context.WithoutCancel(ctx), database.Tenant(d.tenant), func(tx pgx.Tx) error {
				_, err := s.repo.deleteSubscription(ctx, tx, d.tenant, nil, "", &id)
				return err
			})
		}
		return status, err
	case ChannelWebhook:
		secret := s.webhook.secret
		if d.NotificationID != nil {
			var n *Notification
			err := s.d.DB.ReadTx(ctx, database.Tenant(d.tenant), func(tx pgx.Tx) error {
				var err error
				n, err = s.repo.get(ctx, tx, d.tenant, *d.NotificationID)
				return err
			})
			if err != nil && !database.IsNoRows(err) {
				return 0, err
			}
			if n != nil {
				if sec, _ := n.Attributes["webhookSecret"].(string); sec != "" {
					secret = []byte(sec)
				}
			}
		}
		return s.webhook.SendWithSecret(ctx, secret, d.Recipient, d.ID.String(), d.EventType, p.Webhook)
	case ChannelCommand:
		if s.d.Commands == nil || p.CommandID == nil || d.DeviceID == nil {
			return 0, &sendError{Err: errors.New("command channel not available"), Permanent: true}
		}
		err := s.d.Commands(ctx, d.tenant, *p.CommandID, *d.DeviceID, "notification:"+d.ID.String())
		var he *httpx.Error
		if errors.As(err, &he) && he.Status > 0 && he.Status < 500 {
			return he.Status, &sendError{Err: err, Status: he.Status, Permanent: true}
		}
		return 0, err
	}
	return 0, &sendError{Err: fmt.Errorf("unknown channel %q", d.Channel), Permanent: true}
}

func trimErr(err error) *string {
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	msg = strings.Map(func(r rune) rune {
		if r < 0x20 {
			return ' '
		}
		return r
	}, msg)
	return &msg
}

// attempt sends a (leased) delivery and records the outcome with
// exponential backoff (outbox.Backoff) until notifications.maxAttempts,
// after which the delivery is dead.
func (s *Service) attempt(ctx context.Context, d *Delivery) {
	status, err := s.send(ctx, d)
	now := s.now()
	d.Attempts++
	if status != 0 {
		d.ResponseStatus = &status
	}
	switch {
	case err == nil:
		d.Status, d.LastError, d.SentAt = StatusSent, nil, &now
	default:
		d.LastError = trimErr(err)
		var se *sendError
		permanent := errors.As(err, &se) && se.Permanent
		if permanent || d.Attempts >= d.MaxAttempts {
			d.Status = StatusDead
		} else {
			d.Status = StatusFailed
			d.NextAttemptAt = now.Add(outbox.Backoff(d.Attempts, maxRetryDelay))
		}
	}
	if s.d.Metrics != nil {
		s.d.Metrics.Notifications.WithLabelValues(d.Channel, d.Status).Inc()
	}
	werr := s.d.DB.Tx(context.WithoutCancel(ctx), database.Tenant(d.tenant), func(tx pgx.Tx) error {
		return s.repo.finishDelivery(ctx, tx, d)
	})
	if werr != nil {
		s.d.Log.Warn("notification delivery state update failed", "delivery", d.ID, "err", werr)
	}
	if err != nil {
		s.d.Log.Info("notification delivery failed", "delivery", d.ID, "channel", d.Channel, "status", d.Status,
			"attempts", d.Attempts, "err", *d.LastError)
	}
}

// ------------------------------------------------------------ jobs

// Job names.
const (
	RetryJobName = "notifications.retry"
	PurgeJobName = "notifications.purge"
)

// Jobs returns the retry and history-retention jobs.
func (s *Service) Jobs() []scheduler.Job {
	return []scheduler.Job{
		{Name: RetryJobName, Every: 10 * time.Second, Timeout: 5 * time.Minute, Run: func(ctx context.Context) error {
			_, err := s.RetryDue(ctx)
			return err
		}},
		{Name: PurgeJobName, Every: time.Hour, Timeout: 10 * time.Minute, Run: func(ctx context.Context) error {
			_, err := s.Purge(ctx)
			return err
		}},
	}
}

// RetryDue re-sends queued (unsent after a crash) and failed deliveries
// whose backoff elapsed; it returns the number of attempts made.
func (s *Service) RetryDue(ctx context.Context) (int, error) {
	total := 0
	for i := 0; i < 10; i++ {
		var batch []*Delivery
		now := s.now()
		err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
			var err error
			batch, err = s.repo.claimDue(ctx, tx, now, now.Add(sendLease), retryBatchSize)
			return err
		})
		if err != nil {
			return total, err
		}
		for _, d := range batch {
			s.attempt(ctx, d)
		}
		total += len(batch)
		if len(batch) < retryBatchSize || ctx.Err() != nil {
			break
		}
	}
	return total, nil
}

// Purge deletes sent/dead deliveries older than the retention period.
func (s *Service) Purge(ctx context.Context) (int64, error) {
	var n int64
	err := s.d.DB.Tx(ctx, database.System(), func(tx pgx.Tx) error {
		var err error
		n, err = s.repo.purge(ctx, tx, s.now().Add(-s.d.Retention))
		return err
	})
	return n, err
}

// ------------------------------------------------------------ test notification

// Test sends a test notification to the caller through one channel (or all
// available channels) and reports the outcome per channel. Results are also
// recorded in the delivery history. Rate limited per user.
func (s *Service) Test(ctx context.Context, in TestInput) ([]TestResult, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if p.UserID == uuid.Nil {
		return nil, httpx.Forbidden("test notifications require a user")
	}
	channels := []string{}
	if in.Channel != "" {
		if !s.available(ctx, in.Channel) {
			return nil, httpx.Invalid("channel", "channel "+in.Channel+" is not available")
		}
		channels = append(channels, in.Channel)
	} else {
		for _, c := range ImplementedChannels {
			if s.available(ctx, c) && c != ChannelCommand && c != ChannelWebhook {
				channels = append(channels, c)
			}
		}
	}
	if in.WebhookURL != "" {
		if err := s.webhook.ValidateURL(in.WebhookURL); err != nil {
			return nil, httpx.Invalid("webhookUrl", err.Error())
		}
	}
	if !s.testRL.Allow(p.TenantID.String() + ":" + p.UserID.String()) {
		return nil, httpx.ErrRateLimited
	}
	if s.d.Users == nil {
		return nil, httpx.Unavailable("user directory not configured")
	}
	u, err := s.d.Users.GetUser(ctx, p.TenantID, p.UserID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	ec := &eventContext{ev: contracts.Event{ID: uuid.New(), TenantID: p.TenantID, Type: TypeTest, EventTime: now,
		Attributes: map[string]any{}}}
	msg, err := s.render.Render(p.TenantID, s.data(ec, nil, u))
	if err != nil {
		return nil, err
	}
	results := []TestResult{}
	var pending []newDelivery
	uid := u.ID
	for _, ch := range channels {
		switch ch {
		case ChannelCommand:
			results = append(results, TestResult{Channel: ch, Status: "skipped", Error: "command channel cannot be tested"})
			continue
		case ChannelWebhook:
			if in.WebhookURL == "" {
				results = append(results, TestResult{Channel: ch, Status: "skipped", Error: "webhookUrl required"})
				continue
			}
			b, _ := json.Marshal(map[string]any{"type": TypeTest, "tenantId": p.TenantID, "occurredAt": now,
				"message": map[string]string{"subject": msg.Subject, "digest": msg.Digest}})
			pending = append(pending, newDelivery{DedupeKey: "test:" + uuid.NewString(), EventType: TypeTest, UserID: &uid,
				Channel: ch, Recipient: in.WebhookURL, Payload: payload{Subject: msg.Subject, Digest: msg.Digest, Webhook: b}})
			continue
		}
		targets, err := s.userDeliveries(ctx, p.TenantID, ch, u, msg)
		if err != nil {
			return nil, err
		}
		if len(targets) == 0 {
			results = append(results, TestResult{Channel: ch, Status: "skipped", Error: "no address configured for this user"})
			continue
		}
		for _, t := range targets {
			pl := payload{Subject: msg.Subject, Digest: msg.Digest, Devices: t.devices, Tokens: t.tokens}
			if ch == ChannelMail {
				pl.Body = msg.Body
			}
			pending = append(pending, newDelivery{DedupeKey: "test:" + uuid.NewString(), EventType: TypeTest, UserID: &uid,
				Channel: ch, Recipient: t.recipient, Payload: pl})
		}
	}
	created, err := s.createDeliveries(ctx, p.TenantID, pending)
	if err != nil {
		return nil, err
	}
	for _, d := range created {
		d.MaxAttempts = 1 // tests are never retried
		s.attempt(ctx, d)
		r := TestResult{Channel: d.Channel, Status: StatusSent}
		if d.Channel != ChannelPush && d.Channel != ChannelWeb {
			r.Recipient = d.Recipient
		}
		if d.Status != StatusSent {
			r.Status = "failed"
			if d.LastError != nil {
				r.Error = *d.LastError
			}
		}
		results = append(results, r)
	}
	return results, nil
}
