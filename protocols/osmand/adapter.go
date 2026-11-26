// Package osmand implements the OsmAnd / Traccar Client HTTP protocol
// adapter (PR-003): query-string parameters (GET, or POST with a form body)
// and the JSON location body of the Traccar Client background geolocation
// SDK.
//
// Ported from upstream org.traccar.protocol.OsmAndProtocolDecoder (Traccar
// v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
//
// Identity: every request names its device ("id"/"deviceid" parameter or
// JSON "device_id"); it is an identifier, not an authenticator.
//
// Session options: "speed" (upstream osmand.speed / protocol.speed unit for
// the query "speed" parameter: kn (default), kmh, mps, mph), "minAccuracy"
// (upstream osmand.minAccuracy, default 10 m), "timezone" (IANA zone for
// "yyyy-MM-dd HH:mm:ss" timestamps; upstream uses the JVM default zone,
// TrackCore defaults to UTC).
package osmand

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"trackcore/internal/protocol"
)

// ID is the protocol identifier (upstream BaseProtocol.nameFromClass).
const ID = "osmand"

// MaxBody is upstream BaseProtocol.MAX_HTTP_LENGTH (HttpObjectAggregator).
const MaxBody = 64 * 1024

// Adapter implements protocol.HTTPAdapter and protocol.SimHTTPBuilder.
type Adapter struct{}

// New returns the adapter.
func New() *Adapter { return &Adapter{} }

var (
	_ protocol.HTTPAdapter        = (*Adapter)(nil)
	_ protocol.SimHTTPBuilder     = (*Adapter)(nil)
	_ protocol.HTTPCommandEncoder = (*Adapter)(nil)
)

// Manifest implements protocol.HTTPAdapter.
func (a *Adapter) Manifest() protocol.Manifest {
	return protocol.Manifest{
		ID:          ID,
		Name:        "OsmAnd",
		Transports:  []protocol.Transport{protocol.HTTP},
		DefaultPort: 5055,
		MaxFrame:    MaxBody,
		Commands:    []string{protocol.CommandCustom},
		Status:      protocol.StatusImplemented,
		Upstream:    "org.traccar.protocol.OsmAndProtocolDecoder@v6.17.0",
		Auth:        "id-in-every-request",
		RetrySafe:   false,
		Notes: "Commands: custom only (upstream BaseProtocol adds custom to every protocol's data commands); " +
			"OsmAnd/Traccar Client cannot receive pushes, so a command is queued on the live HTTP session " +
			"and its data is returned as the body of the 200 response to the next accepted request, one " +
			"command per request (upstream OsmAndProtocolDecoder readQueuedCommands(deviceId, 1)); " +
			"RetrySafe=false; custom SMS via EncodeText. query (GET/POST form) and JSON body formats; responses: 200 success, 400 unknown/missing device or " +
			"malformed request (upstream answers 404 for unknown devices in the JSON format), 413 oversize body, " +
			"503 ingest failure. Not ported: notificationToken registration (upstream CommandsManager). " +
			"Queued replies are held in gateway memory for the HTTP session lifetime (gateway.udpPeerTtl). 'yyyy-MM-dd HH:mm:ss' timestamps use " +
			"option timezone (default UTC; upstream JVM default zone). Physical devices not verified.",
	}
}

// MaxCommandBytes bounds a command delivered in a response body.
const MaxCommandBytes = 4096

// EncodeHTTPCommand implements protocol.HTTPCommandEncoder: a custom
// command's data is the response body, verbatim (upstream
// OsmAndProtocolDecoder: response = command.getString(Command.KEY_DATA)).
func (a *Adapter) EncodeHTTPCommand(cmd protocol.Command, _ *protocol.Session) ([]byte, error) {
	if cmd.Type != protocol.CommandCustom {
		return nil, fmt.Errorf("%w: osmand supports only %q", protocol.ErrUnsupportedCommand, protocol.CommandCustom)
	}
	data := cmd.String(protocol.CommandKeyData)
	if data == "" {
		return nil, fmt.Errorf("%w: custom command requires attributes.data", protocol.ErrUnsupportedCommand)
	}
	if len(data) > MaxCommandBytes {
		return nil, protocol.ErrFrameTooLarge
	}
	return []byte(data), nil
}

// RespondHTTP implements protocol.HTTPAdapter. On success a queued command
// (res.Reply, set by the gateway) is written as a UTF-8 text body.
func (a *Adapter) RespondHTTP(w http.ResponseWriter, res *protocol.Result, err error) {
	status := http.StatusOK
	switch {
	case err == nil:
	case errors.Is(err, protocol.ErrFrameTooLarge):
		status = http.StatusRequestEntityTooLarge
	case errors.Is(err, protocol.ErrNotIdentified), errors.Is(err, protocol.ErrInvalidFrame):
		status = http.StatusBadRequest
	default:
		status = http.StatusServiceUnavailable
	}
	if err == nil && res != nil && len(res.Reply) > 0 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(res.Reply)))
		w.WriteHeader(status)
		_, _ = w.Write(res.Reply)
		return
	}
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(status)
}
