package compatibility

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"trackcore/internal/core/config"
	"trackcore/protocols/all"
)

// TC-29-005: traccar.xml (Java properties XML) → TrackCore YAML plus a
// per-key report. Every input key is reported with one status; nothing is
// dropped silently:
//
//	mapped          copied to the YAML path
//	converted       copied with a unit conversion (seconds → duration, knots → m/s, …)
//	secret          mapped to a secret reference {env: NAME}; the value is never written
//	admin-setting   runtime server setting (PUT /api/v1/admin/settings), listed in the report
//	device-attribute supported as device/group attribute only (set it there)
//	import-source   describes the Traccar database; use it for `trackcore import-traccar`
//	unsupported     no TrackCore equivalent (reason given)
//	unknown         not a Traccar 6.17.0 key (Keys.java) — typo or newer/older version
//	invalid         value cannot be converted

//go:embed upstream_keys.csv
var upstreamKeysCSV []byte

// UpstreamKey is one Keys.java entry.
type UpstreamKey struct {
	Key, Kind, Type, Const, Scopes, Default string
}

// UpstreamKeys returns the pinned Keys.java table.
func UpstreamKeys() []UpstreamKey {
	r := csv.NewReader(bytes.NewReader(upstreamKeysCSV))
	r.Comment = '#'
	r.FieldsPerRecord = 6
	recs, err := r.ReadAll()
	if err != nil {
		panic("compatibility: upstream_keys.csv: " + err.Error())
	}
	out := make([]UpstreamKey, 0, len(recs))
	for _, rec := range recs[1:] {
		out = append(out, UpstreamKey{rec[0], rec[1], rec[2], rec[3], rec[4], rec[5]})
	}
	return out
}

type convFn func(v string) (any, error)

type keyRule struct {
	status string
	target string
	conv   convFn
	note   string
}

func cStr(v string) (any, error) { return strings.TrimSpace(v), nil }
func cBool(v string) (any, error) {
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return nil, fmt.Errorf("not a boolean")
	}
	return b, nil
}
func cInt(v string) (any, error) {
	i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("not an integer")
	}
	return i, nil
}
func cFloat(v string) (any, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return nil, fmt.Errorf("not a number")
	}
	return f, nil
}
func cSeconds(v string) (any, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return nil, fmt.Errorf("not a number of seconds")
	}
	return (time.Duration(f * float64(time.Second))).String(), nil
}
func cMillis(v string) (any, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return nil, fmt.Errorf("not a number of milliseconds")
	}
	return (time.Duration(f * float64(time.Millisecond))).String(), nil
}
func cKnots(v string) (any, error) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return nil, fmt.Errorf("not a speed")
	}
	return Mps(f), nil
}
func cList(v string) (any, error) {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out, nil
}
func cLogLevel(v string) (any, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "all", "finest", "finer", "fine", "config", "debug":
		return "debug", nil
	case "info":
		return "info", nil
	case "warning", "warn":
		return "warn", nil
	case "severe", "error", "off":
		return "error", nil
	}
	return nil, fmt.Errorf("unknown log level")
}
func cProvider(allowed ...string) convFn {
	return func(v string) (any, error) {
		s := strings.ToLower(strings.TrimSpace(v))
		for _, a := range allowed {
			if s == a {
				return s, nil
			}
		}
		return nil, fmt.Errorf("provider %q not supported (supported: %s)", v, strings.Join(allowed, ", "))
	}
}

// cChannels maps notificator.types to notifications.channels.
func cChannels(v string) (any, error) {
	supported := map[string]bool{"web": true, "mail": true, "sms": true, "telegram": true, "webhook": true, "push": true,
		"firebase": true, "traccar": true, "pushover": true, "whatsapp": true, "command": true}
	var out []string
	var bad []string
	for _, s := range strings.Split(v, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !supported[s] {
			bad = append(bad, s)
			continue
		}
		out = append(out, s)
	}
	if len(bad) > 0 {
		return out, fmt.Errorf("unsupported notificators %s dropped from channels", strings.Join(bad, ","))
	}
	return out, nil
}

func secret(env, target string) keyRule {
	return keyRule{status: "secret", target: target, note: "set environment variable " + env, conv: func(string) (any, error) {
		return map[string]any{"env": env}, nil
	}}
}

func mapped(target string, c convFn) keyRule {
	return keyRule{status: "mapped", target: target, conv: c}
}
func converted(target string, c convFn, note string) keyRule {
	return keyRule{status: "converted", target: target, conv: c, note: note}
}
func unsupported(note string) keyRule { return keyRule{status: "unsupported", note: note} }
func adminSetting(key, note string) keyRule {
	return keyRule{status: "admin-setting", target: key, note: note}
}
func deviceAttr(note string) keyRule   { return keyRule{status: "device-attribute", note: note} }
func importSource(note string) keyRule { return keyRule{status: "import-source", note: note} }

// keyRules is the explicit key table; prefixRules cover families.
var keyRules = map[string]keyRule{
	// web / security
	"web.port":                      mapped("server.port", cInt),
	"web.address":                   mapped("server.host", cStr),
	"web.url":                       mapped("server.publicUrl", cStr),
	"web.origin":                    mapped("security.allowedOrigins", cList),
	"web.sessionTimeout":            converted("security.sessionIdle", cSeconds, "seconds → duration"),
	"web.persistSession":            unsupported("sessions are always persistent until security.sessionTtl"),
	"web.sameSiteCookie":            unsupported("cookies are SameSite=Lax/Strict by identity policy"),
	"web.path":                      unsupported("the Vue UI is embedded"),
	"web.override":                  unsupported("UI overrides are not supported"),
	"web.localizationPath":          unsupported("translations are embedded"),
	"web.cacheControl":              unsupported("static asset caching is fixed"),
	"web.timeout":                   unsupported("HTTP timeouts: server.readTimeout / server.writeTimeout"),
	"web.console":                   unsupported("no H2 console (PostgreSQL only)"),
	"web.showStackTraces":           unsupported("stack traces are never returned to clients"),
	"web.serviceAccountToken":       unsupported("use per-user API tokens (/api/v1/tokens)"),
	"web.requestLog.path":           unsupported("request logs are structured slog lines"),
	"web.requestLog.retainDays":     unsupported("request logs are structured slog lines"),
	"web.disableHealthCheck":        unsupported("health endpoints /healthz and /readyz are always on"),
	"web.healthCheck.dropThreshold": unsupported("readiness is computed from DB/migrations/listeners"),
	"web.showUnknownDevices":        unsupported("unknown devices: /api/v1/admin/unknown-devices"),
	"web.shareDevice.commands":      unsupported("public shares never allow commands"),
	"web.shareDevice.reports":       unsupported("public shares never expose reports"),
	"web.mcp.enable":                unsupported("no MCP endpoint"),
	"totpForce":                     mapped("security.totpEnforce", cBool),
	"totpEnable":                    unsupported("TOTP is always available (security.totpEnforce forces it)"),
	"disableShare": converted("sharing.enabled", func(v string) (any, error) {
		b, err := cBool(v)
		if err != nil {
			return nil, err
		}
		return !b.(bool), nil
	}, "inverted"),
	"users.defaultDeviceLimit":    adminSetting("limits.deviceLimit", ""),
	"users.defaultExpirationDays": unsupported("default account expiration is not implemented"),
	// database (source of the importer, not the TrackCore database)
	"database.url":                             importSource("JDBC URL of the Traccar database: pass the equivalent DSN to `trackcore import-traccar … --source-dsn`"),
	"database.user":                            importSource("Traccar database user (importer source)"),
	"database.password":                        importSource("Traccar database password (importer source; never copied)"),
	"database.driver":                          importSource("selects the importer dialect (postgres|mysql)"),
	"database.driverFile":                      importSource("JDBC driver jar (not used)"),
	"database.changelog":                       importSource("Liquibase changelog: the importer verifies the 6.17.0 schema"),
	"database.memory":                          unsupported("no in-memory database (PostgreSQL only)"),
	"database.maxPoolSize":                     mapped("database.maxConns", cInt),
	"database.maxLifetime":                     converted("database.connMaxLifetime", cMillis, "milliseconds → duration"),
	"database.streamFetchSize":                 unsupported("pgx streams rows natively"),
	"database.checkConnection":                 unsupported("pgx pool health checks are built in"),
	"database.saveOriginal":                    converted("gateway.capturePackets", cBool, "raw frames go to the bounded packet capture, not to positions"),
	"database.saveEmpty":                       unsupported("positions without location are always stored"),
	"database.throttleUnknown":                 unsupported("unknown identifiers are rate limited (gateway.unknownRateLimit)"),
	"database.registerUnknown":                 mapped("tracking.registerUnknown", cBool),
	"database.registerUnknown.defaultCategory": unsupported("auto-registered devices use the default category"),
	"database.registerUnknown.defaultGroupId":  unsupported("auto-registered devices are created without group"),
	"database.registerUnknown.regex":           unsupported("identifier filtering for auto-registration is not implemented"),
	"database.positionPeriod":                  unsupported("position retention: tracking.retentionDays (days)"),
	"database.positionBatchInterval":           unsupported("positions are inserted per frame in pipelined batches"),
	"database.positionBatchSize":               unsupported("positions are inserted per frame in pipelined batches"),
	// status / tracking / gateway
	"status.timeout":               converted("tracking.offlineTimeout", cSeconds, "seconds → duration"),
	"status.ignoreOffline":         unsupported("offline status events are always generated"),
	"server.timeout":               converted("gateway.idleTimeout", cSeconds, "seconds → duration"),
	"server.statistics":            unsupported("no upstream statistics reporting"),
	"server.buffering.threshold":   unsupported("gateway does not buffer for out-of-order frames"),
	"server.delayAcknowledgement":  unsupported("ACKs are sent after commit"),
	"server.nettyBossThreads":      unsupported("Go runtime scheduling"),
	"server.nettyThreads":          unsupported("Go runtime scheduling"),
	"protocols.enable":             keyRule{status: "converted", note: "only listed protocols are enabled"},
	"protocols.defaultTransport":   unsupported("transports follow adapter manifests (protocols.<name>.transports)"),
	"time.override":                deviceAttr("device/group attribute time.override is honoured by the positions pipeline"),
	"time.protocols":               unsupported("time override is configured per device attribute"),
	"decoder.timezone":             deviceAttr("device attribute decoder.timezone"),
	"devicePassword":               deviceAttr("device attribute devicePassword"),
	"location.latitudeHemisphere":  mapped("location.latitudeHemisphere", cStr),
	"location.longitudeHemisphere": mapped("location.longitudeHemisphere", cStr),
	"coordinates.filter":           mapped("coordinates.filter", cBool),
	"coordinates.minError":         mapped("coordinates.minError", cInt),
	"coordinates.maxError":         mapped("coordinates.maxError", cInt),
	"osmand.minAccuracy":           mapped("protocols.osmand.options.minAccuracy", cStr),
	// filters
	"filter.enable":             mapped("filter.enable", cBool),
	"filter.invalid":            mapped("filter.invalid", cBool),
	"filter.zero":               mapped("filter.zero", cBool),
	"filter.duplicate":          mapped("filter.duplicate", cBool),
	"filter.outdated":           mapped("filter.outdated", cBool),
	"filter.future":             converted("filter.future", cSeconds, "seconds → duration"),
	"filter.past":               converted("filter.past", cSeconds, "seconds → duration"),
	"filter.accuracy":           mapped("filter.accuracy", cFloat),
	"filter.approximate":        mapped("filter.approximate", cBool),
	"filter.static":             mapped("filter.static", cBool),
	"filter.distance":           mapped("filter.distance", cFloat),
	"filter.maxSpeed":           converted("filter.maxSpeed", cKnots, "knots → m/s"),
	"filter.minPeriod":          converted("filter.minPeriod", cSeconds, "seconds → duration"),
	"filter.dailyLimit":         mapped("filter.dailyLimit", cInt),
	"filter.globalDailyLimit":   mapped("filter.globalDailyLimit", cInt),
	"filter.dailyLimitInterval": converted("filter.dailyLimitInterval", cSeconds, "seconds → duration"),
	"filter.skipLimit":          converted("filter.skipLimit", cSeconds, "seconds → duration"),
	"filter.skipAttributes":     mapped("filter.skipAttributes", cList),
	"filter.calendar":           mapped("filter.calendar", cBool),
	// events
	"speedLimit":                           converted("events.defaultSpeedLimit", cKnots, "knots → m/s"),
	"fuelDropThreshold":                    mapped("events.fuelDropThreshold", cFloat),
	"fuelIncreaseThreshold":                mapped("events.fuelIncreaseThreshold", cFloat),
	"fuelCapacity":                         deviceAttr("device attribute fuelCapacity"),
	"proximityEnterDistance":               deviceAttr("device attribute proximityEnterDistance"),
	"proximityExitDistance":                deviceAttr("device attribute proximityExitDistance"),
	"unaccompaniedDistance":                deviceAttr("device attribute unaccompaniedDistance"),
	"event.overspeed.minimalDuration":      converted("events.overspeedMinDuration", cSeconds, "seconds → duration"),
	"event.overspeed.thresholdMultiplier":  mapped("events.overspeedThresholdMultiplier", cFloat),
	"event.overspeed.preferLowest":         mapped("events.overspeedPreferLowest", cBool),
	"event.geofence.segmentCrossing":       mapped("events.geofenceSegmentCrossing", cBool),
	"event.ignoreDuplicateAlerts":          mapped("events.ignoreDuplicateAlerts", cBool),
	"event.motion.speedThreshold":          converted("events.motionSpeedThreshold", cKnots, "knots → m/s"),
	"event.behavior.accelerationThreshold": deviceAttr("device attribute event.behavior.accelerationThreshold (m/s²)"),
	"event.behavior.brakingThreshold":      deviceAttr("device attribute event.behavior.brakingThreshold (m/s²)"),
	"event.status.enable":                  unsupported("status events are always generated"),
	// trips / reports
	"report.trip.minimalTripDuration":    converted("trips.minimalTripDuration", cSeconds, "seconds → duration"),
	"report.trip.minimalTripDistance":    mapped("trips.minimalTripDistance", cFloat),
	"report.trip.minimalParkingDuration": converted("trips.minimalParkingDuration", cSeconds, "seconds → duration"),
	"report.trip.minimalNoDataDuration":  converted("trips.minimalNoDataDuration", cSeconds, "seconds → duration"),
	"report.trip.useIgnition":            mapped("trips.useIgnition", cBool),
	"report.trip.newLogic":               unsupported("TrackCore always uses the motion-based trip logic"),
	"report.trip.minDistance":            unsupported("legacy trip logic parameter (report.trip.newLogic=false)"),
	"report.trip.minDuration":            unsupported("legacy trip logic parameter (report.trip.newLogic=false)"),
	"report.trip.stopGap":                unsupported("legacy trip logic parameter (report.trip.newLogic=false)"),
	"report.ignoreOdometer":              unsupported("summary uses odometer when present (device attribute)"),
	"report.periodLimit":                 converted("reports.maxRange", cSeconds, "seconds → duration"),
	"report.maxPositions":                mapped("reports.syncRowLimit", cInt),
	"report.fastThreshold":               unsupported("reports always read stored trips/stops"),
	// media
	"media.path":       mapped("media.path", cStr),
	"media.bufferSize": unsupported("media uploads are bounded by media.maxFileBytes"),
	// openid
	"openid.clientId":          mapped("oidc.clientId", cStr),
	"openid.clientSecret":      secret("TRACKCORE_OIDC_CLIENT_SECRET", "oidc.clientSecret"),
	"openid.issuerUrl":         mapped("oidc.issuer", cStr),
	"openid.force":             mapped("oidc.force", cBool),
	"openid.allowRegistration": mapped("oidc.autoRegister", cBool),
	"openid.adminGroup":        mapped("oidc.adminGroup", cStr),
	"openid.allowGroup":        mapped("oidc.allowGroup", cStr),
	"openid.groupsClaimName":   mapped("oidc.groupsClaim", cStr),
	"openid.authUrl":           unsupported("endpoints come from OIDC discovery (oidc.issuer)"),
	"openid.tokenUrl":          unsupported("endpoints come from OIDC discovery (oidc.issuer)"),
	"openid.userInfoUrl":       unsupported("endpoints come from OIDC discovery (oidc.issuer)"),
	"openid.clients":           unsupported("additional OIDC clients are not supported"),
	// geocoder / geolocation / map matching / speed limit
	"geocoder.enable":                     mapped("geocoder.enabled", cBool),
	"geocoder.type":                       mapped("geocoder.provider", cProvider("nominatim", "google", "opencage", "locationiq", "custom")),
	"geocoder.url":                        mapped("geocoder.url", cStr),
	"geocoder.key":                        secret("TRACKCORE_GEOCODER_KEY", "geocoder.key"),
	"geocoder.language":                   mapped("geocoder.language", cStr),
	"geocoder.format":                     mapped("geocoder.format", cStr),
	"geocoder.cacheSize":                  mapped("geocoder.cacheSize", cInt),
	"geocoder.ignorePositions":            mapped("geocoder.ignorePositions", cBool),
	"geocoder.reuseDistance":              mapped("geocoder.reuseDistance", cFloat),
	"geocoder.onRequest":                  mapped("geocoder.onRequest", cBool),
	"geolocation.enable":                  mapped("geolocation.enabled", cBool),
	"geolocation.type":                    mapped("geolocation.provider", cProvider("google", "unwired", "opencellid", "mls")),
	"geolocation.url":                     mapped("geolocation.url", cStr),
	"geolocation.key":                     secret("TRACKCORE_GEOLOCATION_KEY", "geolocation.key"),
	"geolocation.processInvalidPositions": mapped("geolocation.processInvalidPositions", cBool),
	"geolocation.reuse":                   mapped("geolocation.reuse", cBool),
	"geolocation.requireWifi":             mapped("geolocation.requireWifi", cBool),
	"geolocation.mcc":                     unsupported("default MCC/MNC overrides are not supported"),
	"geolocation.mnc":                     unsupported("default MCC/MNC overrides are not supported"),
	"mapMatcher.enable":                   mapped("mapMatching.enabled", cBool),
	"mapMatcher.type":                     mapped("mapMatching.provider", cProvider("osrm")),
	"mapMatcher.url":                      mapped("mapMatching.url", cStr),
	"mapMatcher.key":                      secret("TRACKCORE_MAPMATCHING_KEY", "mapMatching.key"),
	"speedLimit.enable":                   unsupported("road speed limit providers are not implemented"),
	"speedLimit.type":                     unsupported("road speed limit providers are not implemented"),
	"speedLimit.url":                      unsupported("road speed limit providers are not implemented"),
	"speedLimit.accuracy":                 unsupported("road speed limit providers are not implemented"),
	// mail / sms / notificators
	"mail.smtp.host":                          mapped("notifications.smtp.host", cStr),
	"mail.smtp.port":                          mapped("notifications.smtp.port", cInt),
	"mail.smtp.username":                      mapped("notifications.smtp.username", cStr),
	"mail.smtp.password":                      secret("TRACKCORE_SMTP_PASSWORD", "notifications.smtp.password"),
	"mail.smtp.from":                          mapped("notifications.smtp.from", cStr),
	"mail.smtp.fromName":                      mapped("notifications.smtp.fromName", cStr),
	"mail.smtp.starttls.enable":               mapped("notifications.smtp.startTls", cBool),
	"mail.smtp.starttls.required":             mapped("notifications.smtp.startTls", cBool),
	"mail.smtp.ssl.enable":                    mapped("notifications.smtp.tls", cBool),
	"mail.smtp.ssl.trust":                     unsupported("TLS trust uses the system CA pool"),
	"mail.smtp.ssl.protocols":                 unsupported("TLS versions follow Go defaults (TLS 1.2+)"),
	"mail.smtp.timeout":                       unsupported("SMTP timeouts follow egress.timeout"),
	"mail.smtp.systemOnly":                    unsupported("per-user SMTP settings are not supported (system SMTP only)"),
	"mail.smtp.ignoreUserConfig":              unsupported("per-user SMTP settings are not supported (system SMTP only)"),
	"mail.transport.protocol":                 unsupported("SMTP only"),
	"mail.debug":                              unsupported("use logging.level=debug"),
	"sms.http.url":                            mapped("notifications.sms.url", cStr),
	"sms.http.authorization":                  secret("TRACKCORE_SMS_AUTHORIZATION", "notifications.sms.authorization"),
	"sms.http.template":                       mapped("notifications.sms.template", cStr),
	"sms.http.authorizationHeader":            unsupported("the Authorization header name is fixed"),
	"sms.http.user":                           unsupported("basic credentials: put the encoded header into notifications.sms.authorization"),
	"sms.http.password":                       unsupported("basic credentials: put the encoded header into notifications.sms.authorization"),
	"sms.aws.access":                          adminSetting("sms.aws.access", ""),
	"sms.aws.secret":                          adminSetting("sms.aws.secret", "secret setting (write-only)"),
	"sms.aws.region":                          adminSetting("sms.aws.region", ""),
	"notificator.types":                       converted("notifications.channels", cChannels, "upstream notificator names"),
	"notificator.timeThreshold":               unsupported("notification age threshold is fixed at 15 minutes (upstream default)"),
	"notificator.telegram.key":                secret("TRACKCORE_TELEGRAM_TOKEN", "notifications.telegram.token"),
	"notificator.telegram.chatId":             mapped("notifications.telegram.chatId", cStr),
	"notificator.telegram.sendLocation":       mapped("notifications.telegram.sendLocation", cBool),
	"notificator.telegram.base.url":           mapped("notifications.telegram.apiUrl", cStr),
	"notificator.telegram.proxy.url":          adminSetting("notificator.telegram.proxy.url", "secret setting (write-only)"),
	"notificator.traccar.key":                 adminSetting("notificator.traccar.key", "secret setting (write-only)"),
	"notificator.firebase.serviceAccount":     adminSetting("notificator.firebase.serviceAccount", "secret setting (write-only)"),
	"notificator.firebase.mode":               adminSetting("notificator.firebase.mode", ""),
	"notificator.pushover.user":               adminSetting("notificator.pushover.user", ""),
	"notificator.pushover.token":              adminSetting("notificator.pushover.token", "secret setting (write-only)"),
	"notificator.whatsapp.token":              adminSetting("notificator.whatsapp.token", "secret setting (write-only)"),
	"notificator.whatsapp.phoneNumberId":      adminSetting("notificator.whatsapp.phoneNumberId", ""),
	"notificator.whatsapp.templateName":       adminSetting("notificator.whatsapp.templateName", ""),
	"notificator.whatsapp.templateLanguage":   adminSetting("notificator.whatsapp.templateLanguage", ""),
	"notification.expiration.user":            unsupported("expiration reminders are not implemented"),
	"notification.expiration.user.reminder":   unsupported("expiration reminders are not implemented"),
	"notification.expiration.device":          unsupported("expiration reminders are not implemented"),
	"notification.expiration.device.reminder": unsupported("expiration reminders are not implemented"),
	"notification.block.users":                unsupported("per-user notification blocking is not implemented"),
	"templates.root":                          unsupported("templates are embedded; overrides via /api/v1/notifications/templates"),
	// logging
	"logger.level":           converted("logging.level", cLogLevel, "java.util.logging level → slog level"),
	"logger.console":         unsupported("logs always go to stdout"),
	"logger.file":            unsupported("logs always go to stdout (collect with the container runtime)"),
	"logger.rotate":          unsupported("log rotation is handled by the container runtime"),
	"logger.rotate.interval": unsupported("log rotation is handled by the container runtime"),
	"logger.queries":         unsupported("SQL query logging is not offered"),
	"logger.fullStackTraces": unsupported("stack traces are logged for panics only"),
	"logger.decodeTextData":  unsupported("packet capture stores hex (gateway.capturePackets)"),
	"logger.attributes":      unsupported("position log lines are not printed at info level (privacy)"),
	// processing
	"processing.remoteAddress.enable":                   unsupported("remote address is not stored in positions"),
	"processing.useLinkedDriver":                        unsupported("driver association comes from position identifiers"),
	"processing.copyAttributes.enable":                  unsupported("attribute copying is not implemented"),
	"processing.copyAttributes":                         unsupported("attribute copying is not implemented"),
	"processing.computedAttributes.deviceAttributes":    unsupported("CEL computed attributes always see device attributes (variable device)"),
	"processing.computedAttributes.lastAttributes":      unsupported("CEL computed attributes always see the previous position (variable last)"),
	"processing.computedAttributes.localVariables":      unsupported("CEL has no assignments"),
	"processing.computedAttributes.loops":               unsupported("CEL has no loops"),
	"processing.computedAttributes.newInstanceCreation": unsupported("CEL has no object construction"),
	// commands
	"command.sender":                unsupported("command delivery: gateway sessions or SMS gateway"),
	"command.client.serviceAccount": unsupported("Firebase command delivery is not implemented"),
	"command.findHub.enable":        unsupported("Google Find Hub is not implemented"),
	"command.findHub.url":           unsupported("Google Find Hub is not implemented"),
	"command.findHub.key":           unsupported("Google Find Hub is not implemented"),
	// forwarding
	"server.forward":                unsupported("raw frame forwarding is not implemented"),
	"server.forward.connectTimeout": unsupported("raw frame forwarding is not implemented"),
	"server.forward.writeTimeout":   unsupported("raw frame forwarding is not implemented"),
	"client.connectTimeout":         unsupported("outbound timeouts follow egress.timeout"),
	"client.readTimeout":            unsupported("outbound timeouts follow egress.timeout"),
	// third-party protocol credentials
	"orbcomm.accessId":         unsupported("Orbcomm polling protocol is not implemented"),
	"orbcomm.password":         unsupported("Orbcomm polling protocol is not implemented"),
	"smartcar.managementToken": unsupported("Smartcar integration is not implemented"),
	"suntech.protocolType":     deviceAttr("protocol option (device attribute suntech.protocolType)"),
	"suntech.hbm":              deviceAttr("protocol option (device attribute suntech.hbm)"),
	"ldap.url":                 unsupported("LDAP authentication is not implemented (use OIDC)"),
}

var prefixRules = []struct {
	prefix string
	rule   keyRule
}{
	{"forward.", keyRule{status: "unsupported", note: "position forwarding is configured per forwarder: POST /api/v1/forwarders"}},
	{"event.forward.", keyRule{status: "unsupported", note: "event forwarding is configured per forwarder: POST /api/v1/forwarders"}},
	{"ldap.", unsupported("LDAP authentication is not implemented (use OIDC)")},
	{"broadcast.", unsupported("UDP broadcast of positions is not implemented")},
}

// ConfigRow is one report line.
type ConfigRow struct {
	Key          string `json:"key"`
	Value        string `json:"value"`
	Status       string `json:"status"`
	Target       string `json:"target,omitempty"`
	Note         string `json:"note,omitempty"`
	Default      string `json:"upstreamDefault,omitempty"`
	EqualDefault bool   `json:"equalsUpstreamDefault,omitempty"`
}

// ConfigReport is the translation result.
type ConfigReport struct {
	Source        string            `json:"source"`
	UpstreamPin   string            `json:"upstreamPin"`
	Rows          []ConfigRow       `json:"rows"`
	Counts        map[string]int    `json:"counts"`
	AdminSettings map[string]string `json:"adminSettings,omitempty"`
	EnvRequired   []string          `json:"envRequired,omitempty"`
	ImportSource  map[string]string `json:"importSource,omitempty"`
	Problems      []string          `json:"validationProblems,omitempty"`
}

// secretKey reports keys whose values must never be printed.
func secretKey(k string) bool {
	l := strings.ToLower(k)
	for _, s := range []string{"password", "secret", "key", "token", "authorization", "serviceaccount", "proxy.url", "access"} {
		if strings.HasSuffix(l, s) || strings.Contains(l, "."+s) {
			return true
		}
	}
	return false
}

// parsePropertiesXML reads a Java properties XML file (ordered).
func parsePropertiesXML(r io.Reader) ([][2]string, error) {
	dec := xml.NewDecoder(io.LimitReader(r, 4<<20))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var out [][2]string
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse traccar.xml: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "entry" {
			continue
		}
		var key string
		for _, a := range se.Attr {
			if a.Name.Local == "key" {
				key = a.Value
			}
		}
		var val struct {
			Text string `xml:",chardata"`
		}
		if err := dec.DecodeElement(&val, &se); err != nil {
			return nil, fmt.Errorf("parse traccar.xml entry %q: %w", key, err)
		}
		if key == "" {
			return nil, errors.New("parse traccar.xml: entry without key")
		}
		out = append(out, [2]string{key, strings.TrimSpace(val.Text)})
	}
	return out, nil
}

// setPath sets a dotted path in a nested map.
func setPath(root map[string]any, path string, v any) {
	parts := strings.Split(path, ".")
	cur := root
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	cur[parts[len(parts)-1]] = v
}

// protocolSuffix maps protocol suffix keys to protocol config fields.
var protocolSuffix = map[string]struct {
	field string
	conv  convFn
}{
	".port": {"port", cInt}, ".address": {"host", cStr}, ".ssl": {"tls", cBool}, ".timeout": {"timeout", cSeconds},
}

// ConvertConfig translates traccar.xml entries.
func ConvertConfig(entries [][2]string, source string) (map[string]any, *ConfigReport) {
	known := map[string]UpstreamKey{}
	suffixes := map[string]UpstreamKey{}
	for _, k := range UpstreamKeys() {
		if k.Kind == "suffix" {
			suffixes[k.Key] = k
		} else {
			known[k.Key] = k
		}
	}
	implemented := map[string]bool{}
	allProtocols := map[string]bool{}
	if reg, err := all.NewRegistry(); err == nil {
		for _, mf := range reg.List() {
			allProtocols[mf.ID] = true
		}
		for _, mf := range reg.Implemented() {
			implemented[mf.ID] = true
		}
	}
	out := map[string]any{}
	rep := &ConfigReport{Source: source, UpstreamPin: "traccar v6.17.0 45ae7321fe56688ca26f2f5b62e6dbb7a4737562",
		Counts: map[string]int{}, AdminSettings: map[string]string{}, ImportSource: map[string]string{}}
	envs := map[string]bool{}
	var enableList []string
	for _, e := range entries {
		key, val := e[0], e[1]
		row := ConfigRow{Key: key, Value: val}
		if secretKey(key) && val != "" {
			row.Value = "[REDACTED]"
		}
		rule, ok := keyRules[key]
		if !ok {
			for _, pr := range prefixRules {
				if strings.HasPrefix(key, pr.prefix) {
					rule, ok = pr.rule, true
					break
				}
			}
		}
		if uk, isKnown := known[key]; isKnown {
			row.Default = uk.Default
			row.EqualDefault = uk.Default != "" && uk.Default == val
		}
		switch {
		case ok && key == "protocols.enable":
			enableList, _ = func() ([]string, error) { v, err := cList(val); return v.([]string), err }()
			row.Status, row.Note = rule.status, rule.note
		case ok:
			row.Status, row.Target, row.Note = rule.status, rule.target, rule.note
			switch rule.status {
			case "mapped", "converted", "secret":
				v, err := rule.conv(val)
				if err != nil && v == nil {
					row.Status, row.Note = "invalid", err.Error()
					break
				}
				if err != nil {
					row.Note = strings.TrimSpace(row.Note + "; " + err.Error())
				}
				setPath(out, rule.target, v)
				if rule.status == "secret" {
					env := strings.TrimPrefix(rule.note, "set environment variable ")
					envs[env] = true
				}
			case "admin-setting":
				rep.AdminSettings[rule.target] = row.Value
			case "import-source":
				rep.ImportSource[key] = row.Value
			}
		default:
			if proto, suffix, isProto := splitProtocolKey(key, suffixes); isProto {
				switch {
				case !allProtocols[proto]:
					row.Status, row.Note = "unknown", "no such Traccar protocol"
				case !implemented[proto]:
					row.Status, row.Note = "unsupported", "protocol "+proto+" is not implemented by TrackCore yet"
				default:
					if ps, ok := protocolSuffix[suffix]; ok {
						v, err := ps.conv(val)
						if err != nil {
							row.Status, row.Note = "invalid", err.Error()
							break
						}
						setPath(out, "protocols."+proto+"."+ps.field, v)
						if ps.field == "port" {
							setPath(out, "protocols."+proto+".enabled", true)
						}
						row.Status, row.Target = "mapped", "protocols."+proto+"."+ps.field
					} else {
						setPath(out, "protocols."+proto+".options."+strings.TrimPrefix(suffix, "."), val)
						row.Status, row.Target = "converted", "protocols."+proto+".options."+strings.TrimPrefix(suffix, ".")
						row.Note = "passed to the adapter as a session option; verify the adapter honours it"
					}
				}
			} else if _, isKnown := known[key]; isKnown {
				row.Status, row.Note = "unsupported", "no TrackCore equivalent"
			} else {
				row.Status, row.Note = "unknown", "not a Traccar 6.17.0 configuration key"
			}
		}
		rep.Rows = append(rep.Rows, row)
	}
	if len(enableList) > 0 {
		enabled := map[string]bool{}
		for _, p := range enableList {
			enabled[p] = true
		}
		protos, _ := out["protocols"].(map[string]any)
		for name, v := range protos {
			if pm, ok := v.(map[string]any); ok && !enabled[name] {
				pm["enabled"] = false
			}
		}
	}
	for env := range envs {
		rep.EnvRequired = append(rep.EnvRequired, env)
	}
	sort.Strings(rep.EnvRequired)
	for _, r := range rep.Rows {
		rep.Counts[r.Status]++
	}
	// validate against the real configuration schema
	b, _ := yaml.Marshal(out)
	cfg := config.Default()
	if err := config.Parse(b, &cfg); err != nil {
		rep.Problems = append(rep.Problems, err.Error())
	} else if err := cfg.Validate(); err != nil {
		var ve *config.ValidationError
		if errors.As(err, &ve) {
			rep.Problems = append(rep.Problems, ve.Problems...)
		} else {
			rep.Problems = append(rep.Problems, err.Error())
		}
	}
	return out, rep
}

func splitProtocolKey(key string, suffixes map[string]UpstreamKey) (proto, suffix string, ok bool) {
	i := strings.Index(key, ".")
	if i <= 0 {
		return "", "", false
	}
	proto, suffix = key[:i], key[i:]
	if _, ok := suffixes[suffix]; !ok {
		return "", "", false
	}
	return proto, suffix, true
}

// MarkdownReport renders the report.
func (r *ConfigReport) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# traccar.xml translation report\n\nSource: `%s`  \nUpstream pin: %s\n\n", r.Source, r.UpstreamPin)
	keys := make([]string, 0, len(r.Counts))
	for k := range r.Counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b.WriteString("| status | keys |\n|---|---|\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "| %s | %d |\n", k, r.Counts[k])
	}
	b.WriteString("\n| key | value | status | target | note |\n|---|---|---|---|---|\n")
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | %s |\n", row.Key, mdEscape(row.Value), row.Status, row.Target, mdEscape(row.Note))
	}
	if len(r.EnvRequired) > 0 {
		b.WriteString("\n## Secrets (environment variables to set)\n\n")
		for _, e := range r.EnvRequired {
			fmt.Fprintf(&b, "- `%s`\n", e)
		}
	}
	if len(r.AdminSettings) > 0 {
		b.WriteString("\n## Runtime server settings (PUT /api/v1/admin/settings)\n\n")
		ks := make([]string, 0, len(r.AdminSettings))
		for k := range r.AdminSettings {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			fmt.Fprintf(&b, "- `%s` = `%s`\n", k, r.AdminSettings[k])
		}
	}
	if len(r.ImportSource) > 0 {
		b.WriteString("\n## Importer source (trackcore import-traccar)\n\n")
		ks := make([]string, 0, len(r.ImportSource))
		for k := range r.ImportSource {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			fmt.Fprintf(&b, "- `%s` = `%s`\n", k, r.ImportSource[k])
		}
	}
	if len(r.Problems) > 0 {
		b.WriteString("\n## Validation problems of the generated configuration\n\n")
		for _, p := range r.Problems {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}
	return b.String()
}

func mdEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}

// ConvertConfigMain is the `trackcore convert-config` CLI entry point:
//
//	convert-config [-out trackcore.yaml] [-report report.md] [-format md|json] [-strict] traccar.xml
//
// The YAML goes to -out (default stdout), the report to -report (default
// stdout after the YAML when -out is set, else stderr-free: appended as a
// YAML comment block is never done). Exit error with -strict when any key is
// unsupported, unknown or invalid.
func ConvertConfigMain(ctx context.Context, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("convert-config", flag.ContinueOnError)
	fs.SetOutput(stdout)
	outPath := fs.String("out", "", "write TrackCore YAML to this file (default stdout)")
	repPath := fs.String("report", "", "write the key report to this file (default stdout)")
	format := fs.String("format", "md", "report format: md|json")
	strict := fs.Bool("strict", false, "fail when any key is unsupported, unknown or invalid")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: convert-config [-out file] [-report file] [-format md|json] [-strict] traccar.xml")
	}
	src := fs.Arg(0)
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	entries, err := parsePropertiesXML(f)
	if err != nil {
		return err
	}
	out, rep := ConvertConfig(entries, src)
	y, err := yaml.Marshal(out)
	if err != nil {
		return err
	}
	header := []byte("# Generated by `trackcore convert-config` from " + src + " (Traccar 6.17.0 keys).\n# Review the key report: unsupported keys are NOT represented here.\n")
	y = append(header, y...)
	if *outPath != "" {
		if err := os.WriteFile(*outPath, y, 0o600); err != nil {
			return err
		}
	} else if _, err := stdout.Write(y); err != nil {
		return err
	}
	var rb []byte
	switch *format {
	case "json":
		rb, err = json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
	case "md":
		rb = []byte(rep.Markdown())
	default:
		return fmt.Errorf("unknown report format %q", *format)
	}
	if *repPath != "" {
		if err := os.WriteFile(*repPath, rb, 0o600); err != nil {
			return err
		}
	} else {
		if *outPath == "" {
			_, _ = io.WriteString(stdout, "\n---\n")
		}
		if _, err := stdout.Write(rb); err != nil {
			return err
		}
	}
	_ = ctx
	if *strict && (rep.Counts["unsupported"]+rep.Counts["unknown"]+rep.Counts["invalid"] > 0 || len(rep.Problems) > 0) {
		return fmt.Errorf("convert-config: %d unsupported, %d unknown, %d invalid keys, %d validation problems",
			rep.Counts["unsupported"], rep.Counts["unknown"], rep.Counts["invalid"], len(rep.Problems))
	}
	return nil
}

// ClassifyKey returns the static classification of an upstream key
// (used to assert full inventory coverage).
func ClassifyKey(key string) string {
	if r, ok := keyRules[key]; ok {
		return r.status
	}
	for _, pr := range prefixRules {
		if strings.HasPrefix(key, pr.prefix) {
			return pr.rule.status
		}
	}
	for _, k := range UpstreamKeys() {
		if k.Key == key {
			if k.Kind == "suffix" {
				return "protocol-suffix"
			}
			return "unsupported"
		}
	}
	return "unknown"
}
