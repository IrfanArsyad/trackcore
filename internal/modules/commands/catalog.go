package commands

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"trackcore/internal/core/httpx"
)

// Command types: every org.traccar.model.Command.TYPE_* constant of the
// pinned upstream (Traccar v6.17.0, commit 45ae7321fe56688ca26f2f5b62e6dbb7a4737562).
const (
	TypeCustom           = "custom"
	TypeIdentification   = "deviceIdentification"
	TypePositionSingle   = "positionSingle"
	TypePositionPeriodic = "positionPeriodic"
	TypePositionStop     = "positionStop"
	TypeEngineStop       = "engineStop"
	TypeEngineResume     = "engineResume"
	TypeAlarmArm         = "alarmArm"
	TypeAlarmDisarm      = "alarmDisarm"
	TypeAlarmDismiss     = "alarmDismiss"
	TypeSetTimezone      = "setTimezone"
	TypeRequestPhoto     = "requestPhoto"
	TypePowerOff         = "powerOff"
	TypeRebootDevice     = "rebootDevice"
	TypeFactoryReset     = "factoryReset"
	TypeSendSms          = "sendSms"
	TypeSendUssd         = "sendUssd"
	TypeSosNumber        = "sosNumber"
	TypeSilenceTime      = "silenceTime"
	TypeSetPhonebook     = "setPhonebook"
	TypeMessage          = "message"
	TypeVoiceMessage     = "voiceMessage"
	TypeOutputControl    = "outputControl"
	TypeVoiceMonitoring  = "voiceMonitoring"
	TypeSetAgps          = "setAgps"
	TypeSetIndicator     = "setIndicator"
	TypeConfiguration    = "configuration"
	TypeGetVersion       = "getVersion"
	TypeFirmwareUpdate   = "firmwareUpdate"
	TypeSetConnection    = "setConnection"
	TypeSetOdometer      = "setOdometer"
	TypeGetModemStatus   = "getModemStatus"
	TypeGetDeviceStatus  = "getDeviceStatus"
	TypeSetSpeedLimit    = "setSpeedLimit"
	TypeModePowerSaving  = "modePowerSaving"
	TypeModeDeepSleep    = "modeDeepSleep"
	TypeVideoStart       = "videoStart"
	TypeVideoStop        = "videoStop"
	TypeAlarmGeofence    = "alarmGeofence"
	TypeAlarmBattery     = "alarmBattery"
	TypeAlarmSos         = "alarmSos"
	TypeAlarmRemove      = "alarmRemove"
	TypeAlarmClock       = "alarmClock"
	TypeAlarmSpeed       = "alarmSpeed"
	TypeAlarmFall        = "alarmFall"
	TypeAlarmVibration   = "alarmVibration"
)

// Attribute keys (upstream Command.KEY_*).
const (
	KeyUniqueID       = "uniqueId"
	KeyFrequency      = "frequency"
	KeyLanguage       = "language"
	KeyTimezone       = "timezone"
	KeyDevicePassword = "devicePassword"
	KeyRadius         = "radius"
	KeyMessage        = "message"
	KeyEnable         = "enable"
	KeyData           = "data"
	KeyDuration       = "duration"
	KeyIndex          = "index"
	KeyPhone          = "phone"
	KeyServer         = "server"
	KeyPort           = "port"
	KeyNoQueue        = "noQueue"
)

// Attribute value kinds.
const (
	KindString  = "string"
	KindNumber  = "number"
	KindBoolean = "boolean"
)

// AttrSpec describes one command attribute.
type AttrSpec struct {
	Key       string   `json:"key"`
	Kind      string   `json:"type"`
	Required  bool     `json:"required"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	MaxLength int      `json:"maxLength,omitempty"`
	Integer   bool     `json:"integer,omitempty"`
}

// TypeInfo describes one command type.
type TypeInfo struct {
	Type       string     `json:"type"`
	Attributes []AttrSpec `json:"attributes"`
	// Risky commands may affect vehicle safety or device reachability; they
	// need approval (commands.riskyRequireApproval) and a verified safe state.
	Risky bool `json:"risky"`
	// Retryable commands are idempotent/safe to re-send after a timeout.
	Retryable bool `json:"retryable"`
}

func f(v float64) *float64 { return &v }

func str(key string, req bool, max int) AttrSpec {
	return AttrSpec{Key: key, Kind: KindString, Required: req, MaxLength: max}
}
func num(key string, req bool, min, max float64, integer bool) AttrSpec {
	return AttrSpec{Key: key, Kind: KindNumber, Required: req, Min: f(min), Max: f(max), Integer: integer}
}
func boolean(key string, req bool) AttrSpec {
	return AttrSpec{Key: key, Kind: KindBoolean, Required: req}
}

// MaxCustomData bounds custom command payloads (text or hex).
const MaxCustomData = 512

// Attribute schemas follow the keys read by upstream protocol encoders for
// each type (grep of Command.KEY_* per TYPE_* in org.traccar.protocol.*Encoder).
var catalog = map[string][]AttrSpec{
	TypeCustom:           {str(KeyData, true, MaxCustomData)},
	TypeIdentification:   {},
	TypePositionSingle:   {},
	TypePositionPeriodic: {num(KeyFrequency, true, 1, 7*86400, true)},
	TypePositionStop:     {},
	TypeEngineStop:       {},
	TypeEngineResume:     {},
	TypeAlarmArm:         {},
	TypeAlarmDisarm:      {},
	TypeAlarmDismiss:     {},
	TypeSetTimezone:      {str(KeyTimezone, true, 64)},
	TypeRequestPhoto:     {num(KeyIndex, false, 0, 255, true)},
	TypePowerOff:         {},
	TypeRebootDevice:     {},
	TypeFactoryReset:     {},
	TypeSendSms:          {str(KeyPhone, true, 32), str(KeyMessage, true, 480)},
	TypeSendUssd:         {str(KeyPhone, true, 32)},
	TypeSosNumber:        {num(KeyIndex, true, 0, 255, true), str(KeyPhone, true, 32)},
	TypeSilenceTime:      {str(KeyData, true, 128)},
	TypeSetPhonebook:     {str(KeyData, true, 256)},
	TypeMessage:          {str(KeyMessage, true, 480)},
	TypeVoiceMessage:     {str(KeyData, true, 256)},
	TypeOutputControl:    {num(KeyIndex, true, 0, 255, true), str(KeyData, true, 16)},
	TypeVoiceMonitoring:  {boolean(KeyEnable, false), str(KeyPhone, false, 32)},
	TypeSetAgps:          {boolean(KeyEnable, true)},
	TypeSetIndicator:     {str(KeyData, true, 64)},
	TypeConfiguration:    {str(KeyData, true, MaxCustomData)},
	TypeGetVersion:       {},
	TypeFirmwareUpdate:   {str(KeyData, true, 256)},
	TypeSetConnection:    {str(KeyServer, true, 253), num(KeyPort, true, 1, 65535, true)},
	TypeSetOdometer:      {str(KeyData, true, 32)},
	TypeGetModemStatus:   {},
	TypeGetDeviceStatus:  {},
	TypeSetSpeedLimit:    {str(KeyData, true, 32)},
	TypeModePowerSaving:  {boolean(KeyEnable, true)},
	TypeModeDeepSleep:    {boolean(KeyEnable, true)},
	TypeVideoStart:       {num(KeyIndex, false, 0, 255, true)},
	TypeVideoStop:        {num(KeyIndex, false, 0, 255, true)},
	TypeAlarmGeofence:    {num(KeyRadius, true, 1, 100000, false)},
	TypeAlarmBattery:     {boolean(KeyEnable, true)},
	TypeAlarmSos:         {boolean(KeyEnable, true)},
	TypeAlarmRemove:      {boolean(KeyEnable, true)},
	TypeAlarmClock:       {str(KeyData, true, 128)},
	TypeAlarmSpeed:       {str(KeyData, true, 32)},
	TypeAlarmFall:        {boolean(KeyEnable, true)},
	TypeAlarmVibration:   {boolean(KeyEnable, true)},
}

// commonAttrs are accepted for every type: devicePassword (upstream reads it
// from device attributes when absent) and noQueue (upstream KEY_NO_QUEUE:
// fail instead of queueing when the device is offline).
var commonAttrs = []AttrSpec{str(KeyDevicePassword, false, 64), boolean(KeyNoQueue, false)}

// RiskyTypes are commands that can immobilise or endanger a vehicle, change
// physical outputs, falsify accounting, or make the device unreachable /
// unrecoverable. custom and configuration are risky because their effect is
// unknown to TrackCore.
var RiskyTypes = map[string]bool{
	TypeEngineStop: true, TypeEngineResume: true, TypeOutputControl: true, TypeAlarmArm: true, TypeAlarmDisarm: true,
	TypeSetOdometer: true, TypeFirmwareUpdate: true, TypeRebootDevice: true, TypeFactoryReset: true, TypePowerOff: true,
	TypeSetConnection: true, TypeConfiguration: true, TypeModeDeepSleep: true, TypeCustom: true,
}

// RetryableTypes are idempotent queries/settings safe to re-send.
var RetryableTypes = map[string]bool{
	TypePositionSingle: true, TypePositionPeriodic: true, TypePositionStop: true, TypeIdentification: true,
	TypeGetVersion: true, TypeGetDeviceStatus: true, TypeGetModemStatus: true, TypeSetTimezone: true,
	TypeSetSpeedLimit: true, TypeSetAgps: true, TypeSetIndicator: true,
}

// Known reports a catalog type.
func Known(t string) bool { _, ok := catalog[t]; return ok }

// IsRisky reports whether t requires approval and safe-state validation.
func IsRisky(t string) bool { return RiskyTypes[t] }

// Info returns the descriptor for a known type.
func Info(t string) TypeInfo {
	return TypeInfo{Type: t, Attributes: append([]AttrSpec{}, catalog[t]...), Risky: RiskyTypes[t], Retryable: RetryableTypes[t]}
}

// AllTypes returns the full catalog sorted by type (custom first).
func AllTypes() []TypeInfo {
	names := make([]string, 0, len(catalog))
	for t := range catalog {
		names = append(names, t)
	}
	sort.Slice(names, func(i, j int) bool {
		if names[i] == TypeCustom || names[j] == TypeCustom {
			return names[i] == TypeCustom
		}
		return names[i] < names[j]
	})
	out := make([]TypeInfo, 0, len(names))
	for _, t := range names {
		out = append(out, Info(t))
	}
	return out
}

func badText(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return true
		}
	}
	return false
}

// ValidateAttributes checks attributes against the per-type schema: known
// keys only, value kinds, ranges, lengths and no control characters.
// Numeric JSON values arrive as float64.
func ValidateAttributes(t string, attrs map[string]any) error {
	specs, ok := catalog[t]
	if !ok {
		return httpx.Invalid("type", "unknown command type")
	}
	var v httpx.Validation
	all := map[string]AttrSpec{}
	for _, s := range append(append([]AttrSpec{}, specs...), commonAttrs...) {
		all[s.Key] = s
	}
	for k := range attrs {
		if _, ok := all[k]; !ok {
			v.Addf("attributes."+k, "attribute not supported by %s", t)
		}
	}
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := all[k]
		val, present := attrs[k]
		field := "attributes." + k
		if !present || val == nil {
			v.Check(!s.Required, field, "required")
			continue
		}
		switch s.Kind {
		case KindString:
			sv, ok := val.(string)
			if !ok {
				v.Add(field, "must be a string")
				continue
			}
			if s.Required && strings.TrimSpace(sv) == "" {
				v.Add(field, "required")
				continue
			}
			if s.MaxLength > 0 && utf8.RuneCountInString(sv) > s.MaxLength {
				v.Addf(field, "at most %d characters", s.MaxLength)
			}
			if badText(sv) {
				v.Add(field, "must not contain control characters")
			}
		case KindNumber:
			nv, ok := val.(float64)
			if !ok || math.IsNaN(nv) || math.IsInf(nv, 0) {
				v.Add(field, "must be a number")
				continue
			}
			if s.Integer && nv != math.Trunc(nv) {
				v.Add(field, "must be an integer")
			}
			if (s.Min != nil && nv < *s.Min) || (s.Max != nil && nv > *s.Max) {
				v.Add(field, fmt.Sprintf("must be between %g and %g", *s.Min, *s.Max))
			}
		case KindBoolean:
			if _, ok := val.(bool); !ok {
				v.Add(field, "must be a boolean")
			}
		}
	}
	return v.Err()
}
