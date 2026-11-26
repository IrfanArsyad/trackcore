package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// Client talks to the native TrackCore API (/api/v1) like the web UI:
// cookie session + X-CSRF-Token header on unsafe methods.
type Client struct {
	base *url.URL
	http *http.Client
	csrf string
}

// NewClient creates a client for baseURL (e.g. http://127.0.0.1:8082).
func NewClient(baseURL string, timeout time.Duration) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid server URL %q", baseURL)
	}
	jar, _ := cookiejar.New(nil)
	return &Client{base: u, http: &http.Client{Jar: jar, Timeout: timeout}}, nil
}

// APIError is a non-2xx response.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d %s: %s", e.Status, e.Code, e.Message)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.String()+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		var env struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		_ = json.Unmarshal(data, &env)
		return &APIError{Status: resp.StatusCode, Code: env.Error.Code, Message: env.Error.Message}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// SetupRequired reports whether the first administrator must be created.
func (c *Client) SetupRequired(ctx context.Context) (bool, error) {
	var info struct {
		SetupRequired bool `json:"setupRequired"`
	}
	err := c.do(ctx, http.MethodGet, "/server/info", nil, &info)
	return info.SetupRequired, err
}

// Setup creates the first tenant and server administrator.
func (c *Client) Setup(ctx context.Context, token, email, name, password, tenant string) error {
	return c.do(ctx, http.MethodPost, "/setup", map[string]string{"setupToken": token, "email": email, "name": name,
		"password": password, "tenantName": tenant}, nil)
}

// Login opens a cookie session and remembers the CSRF token.
func (c *Client) Login(ctx context.Context, email, password string) error {
	var s struct {
		CSRFToken string `json:"csrfToken"`
	}
	if err := c.do(ctx, http.MethodPost, "/session", map[string]string{"email": email, "password": password}, &s); err != nil {
		return err
	}
	if s.CSRFToken == "" {
		return errors.New("login response without csrfToken")
	}
	c.csrf = s.CSRFToken
	return nil
}

type idName struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	UniqueID string `json:"uniqueId"`
}

type list struct {
	Items []idName `json:"items"`
}

// EnsureGroup returns the id of the named group, creating it when missing.
func (c *Client) EnsureGroup(ctx context.Context, name, parentID string) (string, bool, error) {
	var l list
	if err := c.do(ctx, http.MethodGet, "/groups", nil, &l); err != nil {
		return "", false, err
	}
	for _, g := range l.Items {
		if g.Name == name {
			return g.ID, false, nil
		}
	}
	in := map[string]any{"name": name}
	if parentID != "" {
		in["parentId"] = parentID
	}
	var g idName
	if err := c.do(ctx, http.MethodPost, "/groups", in, &g); err != nil {
		return "", false, err
	}
	return g.ID, true, nil
}

// EnsureDevice returns the id of the device, creating it when missing.
func (c *Client) EnsureDevice(ctx context.Context, d DemoDevice, groupID string) (string, bool, error) {
	var l list
	if err := c.do(ctx, http.MethodGet, "/devices?uniqueId="+url.QueryEscape(d.UniqueID), nil, &l); err != nil {
		return "", false, err
	}
	for _, x := range l.Items {
		if x.UniqueID == d.UniqueID {
			return x.ID, false, nil
		}
	}
	in := map[string]any{"uniqueId": d.UniqueID, "name": d.Name, "category": d.Category, "model": d.Model,
		"attributes": map[string]any{"synthetic": true}}
	if groupID != "" {
		in["groupId"] = groupID
	}
	var created idName
	if err := c.do(ctx, http.MethodPost, "/devices", in, &created); err != nil {
		return "", false, err
	}
	return created.ID, true, nil
}

// SendGT06 replays points for one device over a GT06 TCP session: login
// first, then location frames. Device ACKs are drained concurrently.
func SendGT06(ctx context.Context, addr, uniqueID string, pts []Point, pace time.Duration) (int, error) {
	d := net.Dialer{Timeout: 10 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	drained := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, conn); close(drained) }()
	login, err := LoginFrame(uniqueID, 1)
	if err != nil {
		return 0, err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if _, err := conn.Write(login); err != nil {
		return 0, err
	}
	time.Sleep(200 * time.Millisecond) // let the gateway identify the session
	sent := 0
	for i, p := range pts {
		if err := ctx.Err(); err != nil {
			return sent, err
		}
		_ = conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := conn.Write(LocationFrame(p, uint16(i+2))); err != nil {
			return sent, err
		}
		sent++
		if pace > 0 {
			time.Sleep(pace)
		}
	}
	// Half-close like a well-behaved device: the gateway ACKs only after each
	// frame is committed, so keep receiving until it has processed every
	// buffered frame and closed its side (closing early would reset the
	// connection and discard frames still queued server-side).
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
	select {
	case <-drained:
	case <-ctx.Done():
		return sent, ctx.Err()
	case <-time.After(2 * time.Minute):
		return sent, errors.New("timed out waiting for the gateway to process all frames")
	}
	return sent, nil
}
