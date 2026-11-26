package telemetry

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"trackcore/internal/core/httpx"
)

// handler adapts HTTP to the service: authenticate (middleware), validate,
// delegate. Authorization lives in the service.
type handler struct{ s *Service }

// maxCalibrationBody bounds calibration request bodies (256 table points fit easily).
const maxCalibrationBody = 64 << 10

func (h handler) sensors(w http.ResponseWriter, r *http.Request) {
	reg, err := h.s.SensorRegistry(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, reg)
}

// parseBucket accepts Go durations (60s, 5m, 1h) or bare seconds.
func parseBucket(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n <= 0 || n > int64(366*24*3600) {
			return 0, httpx.Invalid("bucket", "must be a positive duration")
		}
		return time.Duration(n) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, httpx.Invalid("bucket", "must be a duration such as 60s, 5m or 1h")
	}
	return d, nil
}

func (h handler) series(w http.ResponseWriter, r *http.Request) {
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(ids) != 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "exactly one deviceId required"))
		return
	}
	from, err := httpx.QueryTime(r, "from", true)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	to, err := httpx.QueryTime(r, "to", true)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	bucket, err := parseBucket(r.URL.Query().Get("bucket"))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var keys []string
	for _, v := range r.URL.Query()["keys"] {
		keys = append(keys, strings.Split(v, ",")...)
	}
	if len(keys) > 4*MaxSeriesKeys {
		httpx.WriteError(w, r, httpx.Invalid("keys", "too many keys"))
		return
	}
	res, err := h.s.SeriesFor(r.Context(), SeriesQuery{DeviceID: ids[0], Keys: keys, From: from, To: to, Bucket: bucket})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, res)
}

func (h handler) listCalibrations(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r, 500, 5000)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ids, err := httpx.QueryUUIDs(r, "deviceId")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(ids) > 1 {
		httpx.WriteError(w, r, httpx.Invalid("deviceId", "at most one deviceId"))
		return
	}
	var dev *uuid.UUID
	if len(ids) == 1 {
		dev = &ids[0]
	}
	items, next, err := h.s.ListCalibrations(r.Context(), dev, page)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, httpx.NewList(items, next))
}

func (h handler) getCalibration(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.GetCalibration(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) createCalibration(w http.ResponseWriter, r *http.Request) {
	var in CalibrationInput
	if err := httpx.Decode(w, r, &in, maxCalibrationBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.CreateCalibration(r.Context(), in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Created(w, c)
}

func (h handler) updateCalibration(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in CalibrationInput
	if err := httpx.Decode(w, r, &in, maxCalibrationBody); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.s.UpdateCalibration(r.Context(), id, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.OK(w, c)
}

func (h handler) deleteCalibration(w http.ResponseWriter, r *http.Request) {
	id, err := httpx.PathUUID(r, "id")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.s.DeleteCalibration(r.Context(), id); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.NoContent(w)
}
