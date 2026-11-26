package compatibility

import (
	_ "embed"

	"github.com/go-chi/chi/v5"
)

// Unsupported reasons (COVERAGE.csv notes).
const (
	reasonImpersonation = "administrator impersonation (GET /api/session/{id}) is not offered; use per-user API tokens"
	reasonDeviceImage   = "device images are not stored (no device image store; use /api/v1/media)"
	reasonShare         = "upstream share tokens are login tokens for a temporary user; TrackCore shares are public links (/api/v1/shares)"
	reasonServerOps     = "JVM/server maintenance operations (file upload, gc, cache, reboot) have no TrackCore equivalent"
	reasonSendMessage   = "free-form messages to users through a notificator are not offered (use notifications/test)"
	reasonDevicesReport = "device list spreadsheet report is not implemented (use /api/v1/devices/export)"
	reasonStream        = "live video streaming (HLS) is not implemented"
)

// mountUpstream registers every upstream route (see COVERAGE.csv).
func (m *Module) mountUpstream(r chi.Router) {
	a := m.authed

	// session
	r.Get("/api/session", m.getSession)
	r.Post("/api/session", m.postSession)
	r.Delete("/api/session", a(m.deleteSession))
	r.Get("/api/session/{id:[0-9]+}", writeUnsupported(reasonImpersonation))
	r.Post("/api/session/token", a(m.postSessionToken))
	r.Post("/api/session/token/revoke", a(m.postSessionTokenRevoke))
	r.Get("/api/session/openid/auth", m.openIDAuth)
	r.Get("/api/session/openid/callback", m.openIDCallback)

	// server
	r.Get("/api/server", m.optional(m.getServer))
	r.Put("/api/server", a(m.putServer))
	r.Get("/api/server/geocode", a(m.serverGeocode))
	r.Get("/api/server/timezones", a(m.serverTimezones))
	r.Post("/api/server/file/*", writeUnsupported(reasonServerOps))
	r.Get("/api/server/gc", writeUnsupported(reasonServerOps))
	r.Get("/api/server/cache", writeUnsupported(reasonServerOps))
	r.Post("/api/server/reboot", writeUnsupported(reasonServerOps))
	r.Get("/api/health", m.health)

	// generic CRUD resources
	m.mountEntity(r, userEntity, nil, m.optional(m.postUser))
	r.Post("/api/users/totp", a(m.postUserTOTP))
	m.mountEntity(r, deviceEntity, nil, nil)
	r.Put("/api/devices/{id:[0-9]+}/accumulators", a(m.putAccumulators))
	r.Post("/api/devices/{id:[0-9]+}/image", writeUnsupported(reasonDeviceImage))
	m.mountEntity(r, groupEntity, nil, nil)
	m.mountEntity(r, geofenceEntity, nil, nil)
	m.mountEntity(r, calendarEntity, nil, nil)
	m.mountEntity(r, attributeEntity, m.jexlHook, nil)
	r.Post("/api/attributes/computed/test", a(m.attributeTest))
	m.mountEntity(r, driverEntity, nil, nil)
	m.mountEntity(r, maintenanceEntity, nil, nil)
	m.mountEntity(r, orderEntity, nil, nil)
	m.mountEntity(r, notificationEntity, nil, nil)
	r.Get("/api/notifications/types", a(m.notificationTypes))
	r.Get("/api/notifications/notificators", a(m.notificators))
	r.Post("/api/notifications/test", a(m.notificationTest))
	r.Post("/api/notifications/test/{notificator}", a(m.notificationTest))
	r.Post("/api/notifications/send/{notificator}", writeUnsupported(reasonSendMessage))
	m.mountEntity(r, commandEntity, nil, nil)
	r.Get("/api/commands/send", a(m.commandsForDevice))
	r.Post("/api/commands/send", a(m.sendCommand))
	r.Get("/api/commands/types", a(m.commandTypes))

	// permissions
	r.Get("/api/permissions", a(m.getPermissions))
	r.Post("/api/permissions", a(m.changePermissions(false, true)))
	r.Delete("/api/permissions", a(m.changePermissions(false, false)))
	r.Post("/api/permissions/bulk", a(m.changePermissions(true, true)))
	r.Delete("/api/permissions/bulk", a(m.changePermissions(true, false)))

	// positions & events
	r.Get("/api/positions", a(m.getPositions))
	r.Delete("/api/positions", a(m.deletePositions))
	r.Delete("/api/positions/{id:[0-9]+}", a(m.deletePosition))
	r.Get("/api/positions/kml", a(m.exportPositions("kml")))
	r.Get("/api/positions/csv", a(m.exportPositions("csv")))
	r.Get("/api/positions/gpx", a(m.exportPositions("gpx")))
	r.Get("/api/events/{id:[0-9]+}", a(m.getEvent))

	// reports
	for _, k := range []string{"combined", "route", "events", "geofences", "summary", "trips", "stops"} {
		r.Get("/api/reports/"+k, a(m.report(k)))
		if k != "combined" {
			r.Get("/api/reports/"+k+"/{type}", a(m.report(k)))
		}
	}
	r.Get("/api/reports/devices/{type}", writeUnsupported(reasonDevicesReport))
	r.Get("/api/statistics", a(m.statistics))
	r.Get("/api/audit", a(m.audit))

	// password, share, stream
	r.Post("/api/password/reset", m.passwordReset)
	r.Post("/api/password/update", m.passwordUpdate)
	r.Post("/api/share/device", writeUnsupported(reasonShare))
	r.Post("/api/share/group", writeUnsupported(reasonShare))
	r.Get("/api/stream/{deviceId}/{channel}/live.m3u8", writeUnsupported(reasonStream))
	r.Get("/api/stream/{deviceId}/{channel}/{index}.ts", writeUnsupported(reasonStream))

	// WebSocket
	r.Get("/api/socket", m.serveSocket)
}

// coverageCSV is the per-operation coverage of the pinned upstream API.
//
//go:embed COVERAGE.csv
var coverageCSV []byte

// Coverage returns COVERAGE.csv (method,path,operationId,status,test,notes).
func Coverage() []byte { return append([]byte(nil), coverageCSV...) }
