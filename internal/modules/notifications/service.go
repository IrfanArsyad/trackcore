package notifications

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"trackcore/internal/core/audit"
	"trackcore/internal/core/auth"
	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
	"trackcore/internal/core/database"
	"trackcore/internal/core/egress"
	"trackcore/internal/core/eventbus"
	"trackcore/internal/core/httpx"
	"trackcore/internal/core/metrics"
)

// CommandSender sends a saved command for the "command" channel (upstream
// NotificatorCommand); wire it to commands.Service.SendSavedCommand.
type CommandSender func(ctx context.Context, tenant, savedCommandID, deviceID uuid.UUID, key string) error

// Deps are the constructor dependencies of the notifications service.
type Deps struct {
	DB        *database.DB
	Access    auth.Access               // rule visibility (ObjNotification)
	Directory contracts.DeviceDirectory // device read model / group ancestry
	Users     contracts.UserDirectory   // recipients
	Calendars contracts.CalendarEvaluator
	// Optional readers enriching templates.
	Positions   contracts.PositionReader
	Geofences   contracts.GeofenceReader
	Maintenance contracts.MaintenanceReader
	Drivers     contracts.DriverReader
	Commands    CommandSender // optional "command" channel
	// Settings (admin server settings) holds the upstream notificator keys
	// (pushover, firebase, traccar, whatsapp, telegram proxy, AWS SNS);
	// see SettingKeys. Optional.
	Settings contracts.Settings
	Bus      *eventbus.Bus // "web" channel (notification.web)
	Egress   egress.Policy // all outbound HTTP (telegram, sms, push, webhook)
	Config   config.NotificationsConfig
	SMTPTLS  *tls.Config // optional root CAs for SMTP
	WebURL   string      // server.publicUrl for links
	// MaxEventAge skips notifications for older events (upstream
	// notificator.timeThreshold, default 15 minutes; negative disables).
	MaxEventAge time.Duration
	// Retention of sent/dead delivery history (default 30 days).
	Retention time.Duration
	Metrics   *metrics.Metrics
	Log       *slog.Logger
	Now       func() time.Time
}

// Service implements TC-15 plus contracts.Mailer and contracts.SMSSender.
type Service struct {
	d        Deps
	repo     repo
	render   *renderer
	mailer   *SMTPMailer
	telegram *Telegram
	sms      *HTTPSMS
	push     *WebPush
	webhook  *Webhook
	pushover *Pushover
	firebase *Firebase
	traccar  *TraccarPush
	whatsapp *WhatsApp
	sns      *SNS
	set      settings
	testRL   *httpx.KeyedLimiter
}

var (
	_ contracts.Mailer    = (*Service)(nil)
	_ contracts.SMSSender = (*Service)(nil)
)

// NewService constructs the service and its channel adapters.
func NewService(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Config.MaxAttempts <= 0 {
		d.Config.MaxAttempts = 8
	}
	if d.Config.DefaultLanguage == "" {
		d.Config.DefaultLanguage = "en"
	}
	if d.MaxEventAge == 0 {
		d.MaxEventAge = 15 * time.Minute
	}
	if d.Retention <= 0 {
		d.Retention = 30 * 24 * time.Hour
	}
	d.WebURL = strings.TrimRight(d.WebURL, "/")
	s := &Service{d: d,
		mailer:   NewSMTPMailer(d.Config.SMTP, d.SMTPTLS, 30*time.Second),
		telegram: NewTelegram(d.Config.Telegram, d.Egress),
		sms:      NewHTTPSMS(d.Config.SMS, d.Egress),
		push:     NewWebPush(d.Config.WebPush, d.Egress),
		webhook:  NewWebhook(d.Config.Webhook, d.Egress, d.Now),
		testRL:   httpx.NewKeyedLimiter(0.2, 5, 10000, time.Hour),
		set:      settings{d.Settings},
	}
	client := d.Egress.Client()
	s.pushover = &Pushover{pol: d.Egress, client: client}
	s.firebase = &Firebase{pol: d.Egress, client: client, now: d.Now}
	s.traccar = &TraccarPush{pol: d.Egress, client: client}
	s.whatsapp = &WhatsApp{pol: d.Egress, client: client}
	s.sns = &SNS{pol: d.Egress, client: client, now: d.Now}
	s.telegram.proxy = func(ctx context.Context) string { return s.set.str(ctx, KeyTelegramProxy) }
	s.render = &renderer{load: s.loadTemplate}
	return s
}

func (s *Service) now() time.Time { return s.d.Now().UTC() }

func (s *Service) loadTemplate(tenant uuid.UUID, typ, lang string) (*TemplateInput, time.Time, error) {
	var in *TemplateInput
	var updated time.Time
	err := s.d.DB.ReadTx(context.Background(), database.Tenant(tenant), func(tx pgx.Tx) error {
		var err error
		in, updated, err = s.repo.template(context.Background(), tx, tenant, typ, lang)
		return err
	})
	if database.IsNoRows(err) {
		return nil, time.Time{}, nil
	}
	return in, updated, err
}

// SendMail implements contracts.Mailer (used by reports).
func (s *Service) SendMail(ctx context.Context, m contracts.Mail) error {
	return s.mailer.SendMail(ctx, m)
}

// SendSMS implements contracts.SMSSender (used by commands).
func (s *Service) SendSMS(ctx context.Context, phone, text string) error {
	_, err := s.sendSMS(ctx, phone, text)
	return err
}

// sendSMS uses the HTTP gateway when configured, otherwise Amazon SNS
// (upstream selects SmsManager by configuration the same way).
func (s *Service) sendSMS(ctx context.Context, phone, text string) (int, error) {
	if s.sms.Configured() || !s.snsConfigured(ctx) {
		return s.sms.send(ctx, phone, text)
	}
	p, ok := NormalizePhone(phone)
	if !ok {
		return 0, &sendError{Err: errors.New("invalid phone number"), Permanent: true}
	}
	if len(text) > 1600 {
		text = text[:1600]
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return s.sns.send(ctx, s.set.str(ctx, KeySMSAWSEndpoint), s.set.str(ctx, KeySMSAWSRegion), s.set.str(ctx, KeySMSAWSAccess),
		s.set.str(ctx, KeySMSAWSSecret), p, text)
}

func (s *Service) snsConfigured(ctx context.Context) bool {
	return s.set.str(ctx, KeySMSAWSAccess) != "" && s.set.str(ctx, KeySMSAWSSecret) != "" && s.set.str(ctx, KeySMSAWSRegion) != ""
}

// ------------------------------------------------------------ channels

// ChannelInfo describes one channel for GET /notifications/channels.
type ChannelInfo struct {
	Channel     string `json:"channel"`
	Enabled     bool   `json:"enabled"`    // listed in notifications.channels
	Configured  bool   `json:"configured"` // required settings present
	Implemented bool   `json:"implemented"`
	PublicKey   string `json:"vapidPublicKey,omitempty"`
}

func (s *Service) listed(ctx context.Context, c string) bool {
	if c == ChannelCommand {
		return s.d.Commands != nil
	}
	for _, x := range s.set.list(ctx, KeyNotificatorTypes) {
		if x == c {
			return true
		}
	}
	for _, x := range s.d.Config.Channels {
		if x == c {
			return true
		}
	}
	return false
}

func (s *Service) configured(ctx context.Context, c string) bool {
	switch c {
	case ChannelWeb:
		return s.d.Bus != nil
	case ChannelMail:
		return s.mailer.Configured()
	case ChannelTelegram:
		return s.telegram.Configured()
	case ChannelSMS:
		return s.sms.Configured() || s.snsConfigured(ctx)
	case ChannelPushover:
		return s.set.str(ctx, KeyPushoverToken) != ""
	case ChannelFirebase:
		return s.set.str(ctx, KeyFirebaseAccount) != ""
	case ChannelTraccar:
		return s.set.str(ctx, KeyTraccarKey) != ""
	case ChannelWhatsapp:
		return s.set.str(ctx, KeyWhatsappToken) != "" && s.set.str(ctx, KeyWhatsappPhoneID) != "" && s.set.str(ctx, KeyWhatsappTemplate) != ""
	case ChannelPush:
		return s.push.Configured()
	case ChannelWebhook:
		// the URL and (optionally) the signing secret are per rule; rules
		// without attributes.webhookSecret need the global signing secret,
		// which is enforced when the rule is validated
		return true
	case ChannelCommand:
		return s.d.Commands != nil
	}
	return false
}

// available reports a channel usable in rules.
func (s *Service) available(ctx context.Context, c string) bool {
	return s.listed(ctx, c) && s.configured(ctx, c)
}

// Channels lists every implemented channel with its state.
func (s *Service) Channels(ctx context.Context) ([]ChannelInfo, error) {
	if _, err := auth.Require(ctx); err != nil {
		return nil, err
	}
	out := make([]ChannelInfo, 0, len(ImplementedChannels))
	for _, c := range ImplementedChannels {
		ci := ChannelInfo{Channel: c, Enabled: s.listed(ctx, c), Configured: s.configured(ctx, c), Implemented: true}
		if c == ChannelPush && ci.Configured {
			ci.PublicKey = s.push.PublicKey()
		}
		out = append(out, ci)
	}
	return out, nil
}

// TypeInfo describes a notification event type.
type TypeInfo struct {
	Type   string   `json:"type"`
	Alarms []string `json:"alarms,omitempty"`
}

// Types lists configurable event types (alarm carries its subtypes).
func (s *Service) Types(ctx context.Context) ([]TypeInfo, error) {
	if _, err := auth.Require(ctx); err != nil {
		return nil, err
	}
	out := make([]TypeInfo, 0, len(contracts.EventTypes))
	for _, t := range contracts.EventTypes {
		ti := TypeInfo{Type: t}
		if t == contracts.EventAlarm {
			ti.Alarms = append([]string{}, contracts.AlarmTypes...)
		}
		out = append(out, ti)
	}
	return out, nil
}

// ------------------------------------------------------------ rules CRUD

func (s *Service) visible(ctx context.Context, p *auth.Principal) ([]uuid.UUID, error) {
	ids, all, err := s.d.Access.Visible(ctx, p, auth.ObjNotification)
	if err != nil || all {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	return ids, nil
}

func apply(n *Notification, in *NotificationInput) {
	if in.Type.Set {
		n.Type = ostr(in.Type)
	}
	if in.Always.Set && in.Always.Value != nil {
		n.Always = *in.Always.Value
	}
	if in.Description.Set {
		n.Description = ostr(in.Description)
	}
	if in.CalendarID.Set {
		n.CalendarID = in.CalendarID.Value
	}
	if in.Channels.Set {
		n.Channels = []string{}
		if in.Channels.Value != nil {
			for _, c := range *in.Channels.Value {
				n.Channels = append(n.Channels, strings.TrimSpace(c))
			}
		}
	}
	if in.CommandID.Set {
		n.CommandID = in.CommandID.Value
	}
	if in.Attributes.Set {
		n.Attributes = map[string]any{}
		if in.Attributes.Value != nil {
			n.Attributes = *in.Attributes.Value
		}
	}
}

func (s *Service) validate(ctx context.Context, n *Notification) error {
	if err := validateRule(n, func(c string) bool { return s.available(ctx, c) }, s.webhook.ValidateURL); err != nil {
		return err
	}
	for _, c := range n.Channels {
		if c != ChannelWebhook {
			continue
		}
		sec, set := n.Attributes["webhookSecret"]
		str, _ := sec.(string)
		switch {
		case set && (len(str) < 16 || len(str) > 256):
			return httpx.Invalid("attributes.webhookSecret", "must be a string of 16-256 characters")
		case !set && !s.webhook.Configured():
			return httpx.Invalid("attributes.webhookSecret", "required: no global notifications.webhook.signingSecret is configured")
		}
	}
	return nil
}

// SecretMask replaces attributes.webhookSecret in API output; sending it
// back unchanged keeps the stored secret.
const SecretMask = "********"

func redacted(n *Notification) *Notification {
	if n == nil {
		return nil
	}
	if _, ok := n.Attributes["webhookSecret"]; !ok {
		return n
	}
	c := *n
	c.Attributes = map[string]any{}
	for k, v := range n.Attributes {
		c.Attributes[k] = v
	}
	c.Attributes["webhookSecret"] = SecretMask
	return &c
}

// List returns visible rules.
func (s *Service) List(ctx context.Context, page httpx.Page) ([]*Notification, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	vis, err := s.visible(ctx, p)
	if err != nil {
		return nil, "", err
	}
	var out []*Notification
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.list(ctx, tx, p.TenantID, vis, page.Limit+1, page.Offset)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	for i := range out {
		out[i] = redacted(out[i])
	}
	return httpx.Trim(out, page), page.Next(len(out)), nil
}

// Get returns one visible rule.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*Notification, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanRead(ctx, p, auth.ObjNotification, id); err != nil {
		return nil, err
	}
	var n *Notification
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err = s.repo.get(ctx, tx, p.TenantID, id)
		return err
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("notification")
	}
	return redacted(n), err
}

// Create stores a rule and links it to its creator (the creator becomes a
// recipient for devices they can see).
func (s *Service) Create(ctx context.Context, in NotificationInput) (*Notification, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	n := &Notification{TenantID: p.TenantID, Attributes: map[string]any{}, Channels: []string{}}
	apply(n, &in)
	if err := s.validate(ctx, n); err != nil {
		return nil, err
	}
	var created *Notification
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if created, err = s.repo.insert(ctx, tx, n); err != nil {
			return err
		}
		if err := s.d.Access.GrantOwner(ctx, tx, p, auth.ObjNotification, created.ID); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "notification.create", "notification", created.ID.String())
		e.Details = map[string]any{"type": created.Type, "channels": created.Channels}
		return audit.Record(ctx, tx, e)
	})
	return redacted(created), err
}

// Update applies present fields.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in NotificationInput) (*Notification, error) {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjNotification, id); err != nil {
		return nil, err
	}
	var updated *Notification
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		n, err := s.repo.get(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		old, hadSecret := n.Attributes["webhookSecret"]
		apply(n, &in)
		if v, ok := n.Attributes["webhookSecret"]; ok && v == SecretMask {
			if hadSecret {
				n.Attributes["webhookSecret"] = old
			} else {
				delete(n.Attributes, "webhookSecret")
			}
		}
		if err := s.validate(ctx, n); err != nil {
			return err
		}
		if updated, err = s.repo.update(ctx, tx, n); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "notification.update", "notification", id.String()))
	})
	if database.IsNoRows(err) {
		return nil, httpx.NotFound("notification")
	}
	return redacted(updated), err
}

// Delete removes a rule (delivery history is kept).
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	p, err := auth.RequireWrite(ctx)
	if err != nil {
		return err
	}
	if err := s.d.Access.CanWrite(ctx, p, auth.ObjNotification, id); err != nil {
		return err
	}
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.delete(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("notification")
		}
		if err := s.d.Access.RevokeObject(ctx, tx, p.TenantID, auth.ObjNotification, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "notification.delete", "notification", id.String()))
	})
}

// Links implements module.LinkProvider: device→notification and group→notification.
func (s *Service) Links() map[auth.LinkKey]auth.LinkHandler {
	mk := func(table, col, what string) auth.LinkHandler {
		return auth.LinkHandler{
			Link: func(ctx context.Context, tx pgx.Tx, tenant, owner, id uuid.UUID) error {
				if _, err := s.repo.get(ctx, tx, tenant, id); err != nil {
					if database.IsNoRows(err) {
						return httpx.NotFound("notification")
					}
					return err
				}
				err := s.repo.link(ctx, tx, table, col, tenant, owner, id)
				if database.IsForeignKeyViolation(err) {
					return httpx.NotFound(what)
				}
				return err
			},
			Unlink: func(ctx context.Context, tx pgx.Tx, tenant, owner, id uuid.UUID) error {
				return s.repo.unlink(ctx, tx, table, col, tenant, owner, id)
			},
			List: func(ctx context.Context, tx pgx.Tx, tenant, owner uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.linked(ctx, tx, table, col, tenant, owner)
			},
			ListOwners: func(ctx context.Context, tx pgx.Tx, tenant, property uuid.UUID) ([]uuid.UUID, error) {
				return s.repo.owners(ctx, tx, table, col, tenant, property)
			},
		}
	}
	return map[auth.LinkKey]auth.LinkHandler{
		{Owner: auth.ObjDevice, Property: auth.ObjNotification}: mk("notification_devices", "device_id", "device"),
		{Owner: auth.ObjGroup, Property: auth.ObjNotification}:  mk("notification_groups", "group_id", "group"),
	}
}

// ------------------------------------------------------------ templates API

// TemplateView is an effective template.
type TemplateView struct {
	Type     string `json:"type"`
	Language string `json:"language"`
	Source   string `json:"source"` // default|tenant
	Subject  string `json:"subject"`
	Digest   string `json:"digest"`
	Body     string `json:"body"`
}

// TemplateList is GET /notifications/templates.
type TemplateList struct {
	Types     []string      `json:"types"`
	Languages []string      `json:"languages"`
	Alarms    []string      `json:"alarms"`
	Overrides []templateRow `json:"overrides"`
}

func checkTemplateKey(typ, lang string) error {
	var v httpx.Validation
	v.Check(validTemplateType(typ), "type", "unknown template type")
	ok := false
	for _, l := range Languages {
		ok = ok || l == lang
	}
	v.Check(ok, "language", "unsupported language")
	return v.Err()
}

// Templates lists template types, languages and tenant overrides.
func (s *Service) Templates(ctx context.Context) (*TemplateList, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	out := &TemplateList{Types: sortedTypes(), Languages: Languages, Alarms: contracts.AlarmTypes}
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out.Overrides, err = s.repo.templates(ctx, tx, p.TenantID)
		return err
	})
	return out, err
}

// Template returns the effective template sources.
func (s *Service) Template(ctx context.Context, typ, lang string) (*TemplateView, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkTemplateKey(typ, lang); err != nil {
		return nil, err
	}
	in, _, err := s.loadTemplate(p.TenantID, typ, lang)
	if err != nil {
		return nil, err
	}
	if in != nil {
		return &TemplateView{Type: typ, Language: lang, Source: "tenant", Subject: in.Subject, Digest: in.Digest, Body: in.Body}, nil
	}
	base := typ
	if strings.HasPrefix(typ, contracts.EventAlarm+".") {
		base = contracts.EventAlarm
	}
	def, _ := DefaultTemplate(base, lang)
	return &TemplateView{Type: typ, Language: lang, Source: "default", Subject: def.Subject, Digest: def.Digest, Body: def.Body}, nil
}

// PutTemplate stores a tenant override (tenant administrators).
func (s *Service) PutTemplate(ctx context.Context, typ, lang string, in TemplateInput) (*TemplateView, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkTemplateKey(typ, lang); err != nil {
		return nil, err
	}
	if err := ValidateTemplate(typ, in); err != nil {
		return nil, httpx.Invalid("template", err.Error())
	}
	var by *uuid.UUID
	if p.UserID != uuid.Nil {
		by = &p.UserID
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		if err := s.repo.putTemplate(ctx, tx, p.TenantID, typ, lang, in, by); err != nil {
			return err
		}
		e := audit.FromContext(ctx, "notification.template.update", "notification_template", typ+"/"+lang)
		return audit.Record(ctx, tx, e)
	})
	if err != nil {
		return nil, err
	}
	s.render.invalidate()
	return s.Template(ctx, typ, lang)
}

// DeleteTemplate resets an override to the embedded default.
func (s *Service) DeleteTemplate(ctx context.Context, typ, lang string) error {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return err
	}
	if err := checkTemplateKey(typ, lang); err != nil {
		return err
	}
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.deleteTemplate(ctx, tx, p.TenantID, typ, lang)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("template override")
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "notification.template.reset", "notification_template", typ+"/"+lang))
	})
	s.render.invalidate()
	return err
}

// ------------------------------------------------------------ deliveries / push

// Deliveries lists delivery history: tenant administrators see the tenant,
// other users their own deliveries.
func (s *Service) Deliveries(ctx context.Context, f DeliveryFilter) ([]*Delivery, string, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, "", err
	}
	var v httpx.Validation
	if f.Status != "" {
		v.Check(f.Status == StatusQueued || f.Status == StatusSent || f.Status == StatusFailed || f.Status == StatusDead, "status", "unknown status")
	}
	if f.Channel != "" {
		ok := false
		for _, c := range ImplementedChannels {
			ok = ok || c == f.Channel
		}
		v.Check(ok, "channel", "unknown channel")
	}
	if err := v.Err(); err != nil {
		return nil, "", err
	}
	var user *uuid.UUID
	if !p.IsAdmin() {
		uid := p.UserID
		user = &uid
	}
	var out []*Delivery
	err = s.d.DB.ReadTx(ctx, p.Scope(), func(tx pgx.Tx) error {
		out, err = s.repo.deliveries(ctx, tx, p.TenantID, user, f)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	out = httpx.Trim(out, f.Page)
	s.describeRecipients(ctx, p.TenantID, out)
	return out, f.Page.Next(len(out)), nil
}

// describeRecipients fills UserName/UserEmail from the caller's tenant user
// directory (a web delivery's recipient is the user id), once per user.
func (s *Service) describeRecipients(ctx context.Context, tenant uuid.UUID, ds []*Delivery) {
	if s.d.Users == nil {
		return
	}
	seen := map[uuid.UUID]*contracts.UserInfo{}
	for _, d := range ds {
		if d.UserID == nil {
			continue
		}
		u, ok := seen[*d.UserID]
		if !ok {
			if info, err := s.d.Users.GetUser(ctx, tenant, *d.UserID); err == nil && info.TenantID == tenant {
				u = &info
			}
			seen[*d.UserID] = u
		}
		if u != nil {
			d.UserName, d.UserEmail = u.Name, u.Email
		}
	}
}

// Subscribe registers (or re-assigns) a Web Push subscription for the caller.
func (s *Service) Subscribe(ctx context.Context, in SubscribeInput, userAgent string) (*PushSubscription, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if p.UserID == uuid.Nil {
		return nil, httpx.Forbidden("push subscriptions require a user")
	}
	if !s.available(ctx, ChannelPush) {
		return nil, httpx.Invalid("channel", "web push is not available")
	}
	in.Endpoint = strings.TrimSpace(in.Endpoint)
	if err := s.push.ValidateSubscription(in.Endpoint, in.Keys.P256dh, in.Keys.Auth); err != nil {
		return nil, httpx.Invalid("subscription", err.Error())
	}
	if len(userAgent) > 256 {
		userAgent = userAgent[:256]
	}
	var sub *PushSubscription
	err = s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		var err error
		if sub, err = s.repo.upsertSubscription(ctx, tx, p.TenantID, p.UserID, in, userAgent); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.FromContext(ctx, "notification.push.subscribe", "push_subscription", sub.ID.String()))
	})
	return sub, err
}

// Unsubscribe removes the caller's subscription for an endpoint.
func (s *Service) Unsubscribe(ctx context.Context, endpoint string) error {
	p, err := auth.Require(ctx)
	if err != nil {
		return err
	}
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return httpx.Invalid("endpoint", "required")
	}
	uid := p.UserID
	return s.d.DB.Tx(ctx, p.Scope(), func(tx pgx.Tx) error {
		ok, err := s.repo.deleteSubscription(ctx, tx, p.TenantID, &uid, endpoint, nil)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("subscription")
		}
		return nil
	})
}
