package notifications

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/core/config"
	"trackcore/internal/core/contracts"
)

// Mail limits.
const (
	maxRecipients     = 50
	maxAttachmentSize = 20 << 20
	maxMessageSize    = 25 << 20
)

// SMTPMailer implements contracts.Mailer over SMTP with implicit TLS
// (tls: true, usually port 465) or mandatory STARTTLS (startTls: true),
// optional AUTH PLAIN, and multipart text + HTML bodies with attachments.
// It never sends credentials over an unencrypted connection.
type SMTPMailer struct {
	cfg     config.SMTPConfig
	tls     *tls.Config
	timeout time.Duration
	now     func() time.Time
}

var _ contracts.Mailer = (*SMTPMailer)(nil)

// NewSMTPMailer creates a mailer. tlsConf (optional) overrides root CAs
// (tests, private CAs); ServerName defaults to the SMTP host.
func NewSMTPMailer(cfg config.SMTPConfig, tlsConf *tls.Config, timeout time.Duration) *SMTPMailer {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if cfg.Port == 0 {
		cfg.Port = 587
		if cfg.TLS {
			cfg.Port = 465
		}
	}
	return &SMTPMailer{cfg: cfg, tls: tlsConf, timeout: timeout, now: time.Now}
}

// Configured reports whether host and sender are set.
func (m *SMTPMailer) Configured() bool { return m.cfg.Host != "" && m.cfg.From != "" }

// smtpError wraps server replies; 5xx replies are permanent.
type smtpError struct {
	stage string
	err   error
}

func (e *smtpError) Error() string { return "smtp " + e.stage + ": " + e.err.Error() }
func (e *smtpError) Unwrap() error { return e.err }

// Permanent reports a 5xx SMTP reply or a validation problem.
func (e *smtpError) Permanent() bool {
	var te *textproto.Error
	if errors.As(e.err, &te) {
		return te.Code >= 500
	}
	return e.stage == "validate"
}

func cleanHeader(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

func (m *SMTPMailer) tlsConfig() *tls.Config {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if m.tls != nil {
		c = m.tls.Clone()
	}
	if c.ServerName == "" {
		c.ServerName = m.cfg.Host
	}
	return c
}

// SendMail implements contracts.Mailer.
func (m *SMTPMailer) SendMail(ctx context.Context, msg contracts.Mail) error {
	if !m.Configured() {
		return &smtpError{"validate", errors.New("SMTP is not configured")}
	}
	from, err := mail.ParseAddress(m.cfg.From)
	if err != nil {
		return &smtpError{"validate", errors.New("invalid sender address")}
	}
	if len(msg.To) == 0 || len(msg.To) > maxRecipients {
		return &smtpError{"validate", fmt.Errorf("between 1 and %d recipients required", maxRecipients)}
	}
	var rcpts []string
	for _, to := range msg.To {
		a, err := mail.ParseAddress(to)
		if err != nil || strings.ContainsAny(a.Address, "\r\n<>") {
			return &smtpError{"validate", fmt.Errorf("invalid recipient address %q", cleanHeader(to))}
		}
		rcpts = append(rcpts, a.Address)
	}
	data, err := m.build(from, rcpts, msg)
	if err != nil {
		return &smtpError{"validate", err}
	}
	return m.deliver(ctx, from.Address, rcpts, data)
}

func (m *SMTPMailer) deliver(ctx context.Context, from string, rcpts []string, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	addr := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	d := &net.Dialer{Timeout: m.timeout}
	var conn net.Conn
	var err error
	if m.cfg.TLS {
		conn, err = (&tls.Dialer{NetDialer: d, Config: m.tlsConfig()}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return &smtpError{"connect", err}
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		conn.Close()
		return &smtpError{"greeting", err}
	}
	defer c.Close()
	if err := c.Hello("trackcore"); err != nil {
		return &smtpError{"hello", err}
	}
	if !m.cfg.TLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(m.tlsConfig()); err != nil {
				return &smtpError{"starttls", err}
			}
		} else if m.cfg.StartTLS || m.cfg.Username != "" {
			// fail closed: never send mail or credentials in clear text when
			// encryption was requested or authentication is configured
			return &smtpError{"starttls", errors.New("server does not offer STARTTLS")}
		}
	}
	if m.cfg.Username != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return &smtpError{"auth", errors.New("server does not offer AUTH")}
		}
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password.Get(), m.cfg.Host)); err != nil {
			return &smtpError{"auth", err}
		}
	}
	if err := c.Mail(from); err != nil {
		return &smtpError{"mail from", err}
	}
	for _, r := range rcpts {
		if err := c.Rcpt(r); err != nil {
			return &smtpError{"rcpt to", err}
		}
	}
	w, err := c.Data()
	if err != nil {
		return &smtpError{"data", err}
	}
	if _, err := w.Write(data); err != nil {
		return &smtpError{"data", err}
	}
	if err := w.Close(); err != nil {
		return &smtpError{"data", err}
	}
	if err := c.Quit(); err != nil {
		var te *textproto.Error
		if errors.As(err, &te) {
			return nil // message accepted; QUIT reply is irrelevant
		}
	}
	return nil
}

func randomToken() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// build renders an RFC 5322 message: multipart/alternative (text + HTML),
// wrapped in multipart/mixed when attachments are present.
func (m *SMTPMailer) build(from *mail.Address, to []string, msg contracts.Mail) ([]byte, error) {
	var buf bytes.Buffer
	sender := mail.Address{Name: cleanHeader(m.cfg.FromName), Address: from.Address}
	if sender.Name == "" {
		sender.Name = from.Name
	}
	h := textproto.MIMEHeader{}
	h.Set("From", sender.String())
	h.Set("To", strings.Join(to, ", "))
	h.Set("Subject", mime.QEncoding.Encode("utf-8", cleanHeader(msg.Subject)))
	h.Set("Date", m.now().UTC().Format(time.RFC1123Z))
	domain := from.Address[strings.LastIndexByte(from.Address, '@')+1:]
	h.Set("Message-ID", "<"+randomToken()+"@"+domain+">")
	h.Set("MIME-Version", "1.0")
	h.Set("Auto-Submitted", "auto-generated")

	alt := func(w *multipart.Writer) error {
		text := msg.Text
		if text == "" && msg.HTML == "" {
			text = msg.Subject
		}
		if text != "" {
			pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/plain; charset=utf-8"},
				"Content-Transfer-Encoding": {"quoted-printable"}})
			if err != nil {
				return err
			}
			qp := quotedprintable.NewWriter(pw)
			if _, err := qp.Write([]byte(text)); err != nil {
				return err
			}
			if err := qp.Close(); err != nil {
				return err
			}
		}
		if msg.HTML != "" {
			pw, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/html; charset=utf-8"},
				"Content-Transfer-Encoding": {"quoted-printable"}})
			if err != nil {
				return err
			}
			qp := quotedprintable.NewWriter(pw)
			if _, err := qp.Write([]byte(msg.HTML)); err != nil {
				return err
			}
			if err := qp.Close(); err != nil {
				return err
			}
		}
		return w.Close()
	}
	writeHeader := func(h textproto.MIMEHeader) {
		for _, k := range []string{"From", "To", "Subject", "Date", "Message-ID", "MIME-Version", "Auto-Submitted", "Content-Type"} {
			if v := h.Get(k); v != "" {
				fmt.Fprintf(&buf, "%s: %s\r\n", k, v)
			}
		}
		buf.WriteString("\r\n")
	}
	if len(msg.Attachments) == 0 {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		h.Set("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
		writeHeader(h)
		if err := alt(mw); err != nil {
			return nil, err
		}
		buf.Write(body.Bytes())
		return buf.Bytes(), nil
	}
	var body bytes.Buffer
	mixed := multipart.NewWriter(&body)
	h.Set("Content-Type", "multipart/mixed; boundary="+mixed.Boundary())
	writeHeader(h)
	var altBody bytes.Buffer
	aw := multipart.NewWriter(&altBody)
	pw, err := mixed.CreatePart(textproto.MIMEHeader{"Content-Type": {"multipart/alternative; boundary=" + aw.Boundary()}})
	if err != nil {
		return nil, err
	}
	if err := alt(aw); err != nil {
		return nil, err
	}
	if _, err := pw.Write(altBody.Bytes()); err != nil {
		return nil, err
	}
	total := 0
	for _, a := range msg.Attachments {
		if len(a.Data) > maxAttachmentSize {
			return nil, fmt.Errorf("attachment %q too large", cleanHeader(a.Name))
		}
		total += len(a.Data)
		ct := a.ContentType
		if mt, params, err := mime.ParseMediaType(ct); err == nil {
			ct = mime.FormatMediaType(mt, params)
		} else {
			ct = "application/octet-stream"
		}
		name := strings.Map(func(r rune) rune {
			if r < 0x20 || r == '/' || r == '\\' || r == '"' {
				return '_'
			}
			return r
		}, a.Name)
		if name == "" {
			name = "attachment"
		}
		part, err := mixed.CreatePart(textproto.MIMEHeader{"Content-Type": {ct}, "Content-Transfer-Encoding": {"base64"},
			"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": name})}})
		if err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(a.Data)
		for len(enc) > 76 {
			if _, err := part.Write([]byte(enc[:76] + "\r\n")); err != nil {
				return nil, err
			}
			enc = enc[76:]
		}
		if _, err := part.Write([]byte(enc + "\r\n")); err != nil {
			return nil, err
		}
	}
	if total > maxMessageSize {
		return nil, errors.New("message too large")
	}
	if err := mixed.Close(); err != nil {
		return nil, err
	}
	buf.Write(body.Bytes())
	return buf.Bytes(), nil
}
