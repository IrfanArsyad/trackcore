package protocol

// Position attribute keys and alarm values mirroring upstream
// org.traccar.model.Position (Traccar v6.17.0, commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0). Adapters must use
// these names so stored attributes stay compatible with the upstream API,
// computed attributes and notification templates.
//
// Units follow upstream comments; TrackCore stores Position.Speed in m/s but
// attribute values keep the upstream unit (e.g. KeyObdSpeed is km/h).
const (
	KeyOriginal          = "raw"
	KeyIndex             = "index"
	KeyHDOP              = "hdop"
	KeyVDOP              = "vdop"
	KeyPDOP              = "pdop"
	KeySatellites        = "sat" // in use
	KeySatellitesVisible = "satVisible"
	KeyRSSI              = "rssi"
	KeyGPS               = "gps"
	KeyRoaming           = "roaming"
	KeyEvent             = "event"
	KeyAlarm             = "alarm"
	KeyStatus            = "status"
	KeyOdometer          = "odometer"        // meters
	KeyOdometerService   = "serviceOdometer" // meters
	KeyOdometerTrip      = "tripOdometer"    // meters
	KeyHours             = "hours"           // milliseconds
	KeySteps             = "steps"
	KeyHeartRate         = "heartRate"
	KeyInput             = "input"
	KeyOutput            = "output"
	KeyImage             = "image"
	KeyVideo             = "video"
	KeyAudio             = "audio"

	// The units for the below keys vary upstream; preferred units noted.
	KeyPower           = "power"           // volts
	KeyBattery         = "battery"         // volts
	KeyBatteryLevel    = "batteryLevel"    // percentage
	KeyFuel            = "fuel"            // liters
	KeyFuelUsed        = "fuelUsed"        // liters
	KeyFuelConsumption = "fuelConsumption" // liters/hour
	KeyFuelLevel       = "fuelLevel"       // percentage
	KeyEnergy          = "energy"          // kwh
	KeyEnergyLevel     = "energyLevel"     // percentage

	KeyVersionFw     = "versionFw"
	KeyVersionHw     = "versionHw"
	KeyType          = "type"
	KeyIgnition      = "ignition"
	KeyBusiness      = "business"
	KeyFlags         = "flags"
	KeyAntenna       = "antenna"
	KeyCharge        = "charge"
	KeyIP            = "ip"
	KeyArchive       = "archive"
	KeyDistance      = "distance"      // meters
	KeyTotalDistance = "totalDistance" // meters
	KeyRPM           = "rpm"
	KeyVIN           = "vin"
	KeyApproximate   = "approximate"
	KeyThrottle      = "throttle"
	KeyMotion        = "motion"
	KeyArmed         = "armed"
	KeyGeofence      = "geofence"
	KeyAcceleration  = "acceleration"
	KeyHumidity      = "humidity"
	KeyDeviceTemp    = "deviceTemp"  // celsius
	KeyCoolantTemp   = "coolantTemp" // celsius
	KeyEngineLoad    = "engineLoad"
	KeyEngineTemp    = "engineTemp"
	KeyOperator      = "operator"
	KeyCommand       = "command"
	KeyBlocked       = "blocked"
	KeyLock          = "lock"
	KeyDoor          = "door"
	KeyAxleWeight    = "axleWeight"
	KeyGSensor       = "gSensor"
	KeyICCID         = "iccid"
	KeyPhone         = "phone"
	KeySpeedLimit    = "speedLimit"
	KeyDrivingTime   = "drivingTime"

	KeyDTCs        = "dtcs"
	KeyOBDSpeed    = "obdSpeed"    // km/h
	KeyOBDOdometer = "obdOdometer" // meters

	KeyResult = "result"

	KeyDriverUniqueID = "driverUniqueId"
	KeyCard           = "card"

	// Prefixes; upstream indexes start with 1, not 0.
	PrefixTemp  = "temp"
	PrefixADC   = "adc"
	PrefixIO    = "io"
	PrefixCount = "count"
	PrefixIn    = "in"
	PrefixOut   = "out"
)

// Alarm values for attributes[KeyAlarm] (upstream Position.ALARM_*). Multiple
// alarms in one position are joined with "," like upstream Position.addAlarm.
const (
	AlarmGeneral        = "general"
	AlarmSOS            = "sos"
	AlarmVibration      = "vibration"
	AlarmMovement       = "movement"
	AlarmLowSpeed       = "lowspeed"
	AlarmOverspeed      = "overspeed"
	AlarmFallDown       = "fallDown"
	AlarmLowPower       = "lowPower"
	AlarmLowBattery     = "lowBattery"
	AlarmFault          = "fault"
	AlarmPowerOff       = "powerOff"
	AlarmPowerOn        = "powerOn"
	AlarmDoor           = "door"
	AlarmLock           = "lock"
	AlarmUnlock         = "unlock"
	AlarmGeofence       = "geofence"
	AlarmGeofenceEnter  = "geofenceEnter"
	AlarmGeofenceExit   = "geofenceExit"
	AlarmGPSAntennaCut  = "gpsAntennaCut"
	AlarmAccident       = "accident"
	AlarmTow            = "tow"
	AlarmIdle           = "idle"
	AlarmHighRPM        = "highRpm"
	AlarmAcceleration   = "hardAcceleration"
	AlarmBraking        = "hardBraking"
	AlarmCornering      = "hardCornering"
	AlarmLaneChange     = "laneChange"
	AlarmFatigueDriving = "fatigueDriving"
	AlarmPowerCut       = "powerCut"
	AlarmPowerRestored  = "powerRestored"
	AlarmJamming        = "jamming"
	AlarmTemperature    = "temperature"
	AlarmParking        = "parking"
	AlarmBonnet         = "bonnet"
	AlarmFootBrake      = "footBrake"
	AlarmFuelLeak       = "fuelLeak"
	AlarmTampering      = "tampering"
	AlarmRemoving       = "removing"
)

// Command types (upstream org.traccar.model.Command.TYPE_*), used in
// Manifest.Commands and Command.Type.
const (
	CommandCustom           = "custom"
	CommandIdentification   = "deviceIdentification"
	CommandPositionSingle   = "positionSingle"
	CommandPositionPeriodic = "positionPeriodic"
	CommandPositionStop     = "positionStop"
	CommandEngineStop       = "engineStop"
	CommandEngineResume     = "engineResume"
	CommandAlarmArm         = "alarmArm"
	CommandAlarmDisarm      = "alarmDisarm"
	CommandAlarmDismiss     = "alarmDismiss"
	CommandSetTimezone      = "setTimezone"
	CommandRequestPhoto     = "requestPhoto"
	CommandPowerOff         = "powerOff"
	CommandRebootDevice     = "rebootDevice"
	CommandFactoryReset     = "factoryReset"
	CommandSendSMS          = "sendSms"
	CommandSendUSSD         = "sendUssd"
	CommandSOSNumber        = "sosNumber"
	CommandSilenceTime      = "silenceTime"
	CommandSetPhonebook     = "setPhonebook"
	CommandMessage          = "message"
	CommandVoiceMessage     = "voiceMessage"
	CommandOutputControl    = "outputControl"
	CommandVoiceMonitoring  = "voiceMonitoring"
	CommandSetAGPS          = "setAgps"
	CommandSetIndicator     = "setIndicator"
	CommandConfiguration    = "configuration"
	CommandGetVersion       = "getVersion"
	CommandFirmwareUpdate   = "firmwareUpdate"
	CommandSetConnection    = "setConnection"
	CommandSetOdometer      = "setOdometer"
	CommandGetModemStatus   = "getModemStatus"
	CommandGetDeviceStatus  = "getDeviceStatus"
	CommandSetSpeedLimit    = "setSpeedLimit"
	CommandModePowerSaving  = "modePowerSaving"
	CommandModeDeepSleep    = "modeDeepSleep"
	CommandAlarmGeofence    = "alarmGeofence"
	CommandAlarmBattery     = "alarmBattery"
	CommandAlarmSOS         = "alarmSos"
	CommandAlarmRemove      = "alarmRemove"
	CommandAlarmClock       = "alarmClock"
	CommandAlarmSpeed       = "alarmSpeed"
	CommandAlarmFall        = "alarmFall"
	CommandAlarmVibration   = "alarmVibration"
	CommandVideoStart       = "videoStart"
	CommandVideoStop        = "videoStop"
)

// Command attribute keys (upstream Command.KEY_*).
const (
	CommandKeyUniqueID       = "uniqueId"
	CommandKeyFrequency      = "frequency"
	CommandKeyLanguage       = "language"
	CommandKeyTimezone       = "timezone"
	CommandKeyDevicePassword = "devicePassword"
	CommandKeyRadius         = "radius"
	CommandKeyMessage        = "message"
	CommandKeyEnable         = "enable"
	CommandKeyData           = "data"
	CommandKeyDuration       = "duration"
	CommandKeyIndex          = "index"
	CommandKeyPhone          = "phone"
	CommandKeyServer         = "server"
	CommandKeyPort           = "port"
	CommandKeyNoQueue        = "noQueue"
)

// AddAlarm appends an alarm like upstream Position.addAlarm: empty values are
// ignored and multiple alarms are comma-joined.
func (p *Position) AddAlarm(alarm string) {
	if alarm == "" {
		return
	}
	if cur, ok := p.Attributes[KeyAlarm].(string); ok {
		p.Set(KeyAlarm, cur+","+alarm)
		return
	}
	p.Set(KeyAlarm, alarm)
}

// Has reports whether attribute key is present.
func (p *Position) Has(key string) bool {
	_, ok := p.Attributes[key]
	return ok
}
