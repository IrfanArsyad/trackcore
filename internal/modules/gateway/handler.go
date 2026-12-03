package gateway

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
	gw "trackcore/internal/gateway"
	"trackcore/internal/gateway/session"
)

// handler adapts HTTP to the service (authorization lives in the service).
type handler struct{ s *Service }

func (h handler) listProtocols(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := ProtocolFilter{Status: q.Get("status"), Query: q.Get("q")}
	if e := q.Get("enabled"); e != "" {
		b, err := strconv.ParseBool(e)
		if err != nil {
			httpx.WriteError(w, r, httpx.Invalid("enabled", "must be true|false"))
			return
		}
		f.Enabled = &b
	}
	items, err := h.s.ListProtocols(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, ""))
}

func (h handler) getProtocol(w http.ResponseWriter, r *http.Request) {
	v, err := h.s.GetProtocol(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, v)
}

func (h handler) updateProtocol(w http.ResponseWriter, r *http.Request) {
	var in UpdateProtocolInput
	if err := httpx.Decode(w, r, &in, 4<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.s.UpdateProtocol(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, v)
}

func (h handler) connections(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := session.Filter{Protocol: q.Get("protocol"), UniqueID: q.Get("uniqueId")}
	if s := q.Get("deviceId"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			httpx.WriteError(w, r, httpx.Invalid("deviceId", "invalid id"))
			return
		}
		f.DeviceID = id
	}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, httpx.Invalid("limit", "must be a positive integer"))
			return
		}
		f.Limit = n
	}
	v, err := h.s.Connections(r.Context(), f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, v)
}

func (h handler) packets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pq := PacketQuery{Protocol: q.Get("protocol"), UniqueID: q.Get("uniqueId"), Source: q.Get("source")}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, httpx.Invalid("limit", "must be a positive integer"))
			return
		}
		pq.Limit = n
	}
	if s := q.Get("cursor"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			httpx.WriteError(w, r, httpx.Invalid("cursor", "invalid cursor"))
			return
		}
		pq.BeforeID = n
	}
	items, err := h.s.Packets(r.Context(), pq)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	next := ""
	if pq.Limit > 0 && len(items) == pq.Limit && items[len(items)-1].ID > 0 {
		next = strconv.FormatInt(items[len(items)-1].ID, 10)
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) replay(w http.ResponseWriter, r *http.Request) {
	var in gw.ReplayRequest
	if err := httpx.Decode(w, r, &in, 2*gw.MaxReplayBytes+(8<<10)); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.s.Replay(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}

func (h handler) listUnknown(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 100, 1000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	items, err := h.s.ListUnknown(r.Context(), q.Get("protocol"), strings.TrimSpace(q.Get("uniqueId")), page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(httpx.Trim(items, page), page.Next(len(items))))
}

func (h handler) registerUnknown(w http.ResponseWriter, r *http.Request) {
	var in RegisterUnknownInput
	if err := httpx.Decode(w, r, &in, 4<<10); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ref, err := h.s.RegisterUnknown(r.Context(), strings.TrimSpace(chi.URLParam(r, "uniqueId")), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, ref)
}

func (h handler) deleteUnknown(w http.ResponseWriter, r *http.Request) {
	if err := h.s.DeleteUnknown(r.Context(), chi.URLParam(r, "uniqueId")); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
