package compatibility

import (
	"net/http"
	"strconv"
	"time"

	"trackcore/internal/core/httpx"
)

// shareObject implements POST /api/share/device and /api/share/group (form
// deviceId|groupId, expiration). Upstream creates a temporary read-only user
// and returns its login token, which traccar-web turns into
// "<origin>/?token=<token>". TrackCore answers with a native public share
// (POST /shares, read-only live location, never commands or reports): the
// web UI routes "/?token=<share token>" to the public share page. The
// expiration is bounded by sharing.maxTtl (native validation, 400).
func (m *Module) shareObject(k Kind, field string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := parseForm(w, r); err != nil {
			m.fail(w, r, k, err)
			return
		}
		legacy, err := strconv.ParseInt(r.PostForm.Get(field), 10, 64)
		if err != nil || legacy <= 0 {
			m.fail(w, r, k, badRequest(field+" required"))
			return
		}
		id, err := m.xf(r).uuid(k, legacy)
		if err != nil {
			m.fail(w, r, k, err)
			return
		}
		body := obj{"name": "Shared through the Traccar API"}
		if k == KindDevice {
			body["deviceIds"] = []string{id.String()}
		} else {
			body["groupIds"] = []string{id.String()}
		}
		if e := r.PostForm.Get("expiration"); e != "" {
			t, err := httpx.ParseTime(e)
			if err != nil {
				m.fail(w, r, k, badRequest("invalid expiration"))
				return
			}
			body["expiresAt"] = t.UTC().Format(time.RFC3339Nano)
		}
		var created struct {
			Token string `json:"token"`
		}
		if _, err := m.jsonCall(r.Context(), r, http.MethodPost, "/shares", nil, body, &created); err != nil {
			m.fail(w, r, k, err)
			return
		}
		writeText(w, http.StatusOK, created.Token)
	}
}
