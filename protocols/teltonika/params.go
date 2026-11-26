package teltonika

import (
	"fmt"
	"regexp"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

// IO element mapping ported from the static PARAMETERS table of upstream
// org.traccar.protocol.TeltonikaProtocolDecoder (Traccar v6.17.0, commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562, Apache-2.0).
//
// Java value types are preserved: readUnsignedByte/readShort/readByte and
// readUnsignedShort values become int (Java Integer), readUnsignedInt and
// readLong values become int64 (Java Long), divisions by x.0 become float64.

type modelPred func(model string) bool

type ioHandler struct {
	pred modelPred
	fn   func(p *protocol.Position, r *binary.Reader)
}

func matchModel(re string) modelPred {
	rx := regexp.MustCompile(`^(?:` + re + `)$`)
	return func(m string) bool { return m != "" && rx.MatchString(m) }
}

var (
	anyModel modelPred = func(string) bool { return true }
	fmbXXX             = matchModel(`FM[B-Z]...|MTB100|MSP500`)
	fmb6XX             = matchModel(`FM.6..`)
	tatXXX             = matchModel(`T.T...`)
	ftXXX              = matchModel(`(FT[A-Z]|AT[CM])\d{3}`)
)

func or(a, b modelPred) modelPred  { return func(m string) bool { return a(m) || b(m) } }
func and(a, b modelPred) modelPred { return func(m string) bool { return a(m) && b(m) } }
func not(a modelPred) modelPred    { return func(m string) bool { return !a(m) } }
func equals(s string) modelPred    { return func(m string) bool { return m == s } }

var parameters = map[int][]ioHandler{}

func register(id int, pred modelPred, fn func(p *protocol.Position, r *binary.Reader)) {
	parameters[id] = append(parameters[id], ioHandler{pred, fn})
}

func u8(r *binary.Reader) int    { return int(r.U8()) }
func u16(r *binary.Reader) int   { return int(r.U16()) }
func s16(r *binary.Reader) int   { return int(r.I16()) }
func u32(r *binary.Reader) int64 { return int64(r.U32()) }

func setBool(key string) func(p *protocol.Position, r *binary.Reader) {
	return func(p *protocol.Position, r *binary.Reader) { p.Set(key, r.U8() > 0) }
}

func alarmIf(alarm string) func(p *protocol.Position, r *binary.Reader) {
	return func(p *protocol.Position, r *binary.Reader) {
		if r.U8() > 0 {
			p.AddAlarm(alarm)
		}
	}
}

func init() {
	for i := 1; i <= 4; i++ {
		register(i, anyModel, setBool(fmt.Sprintf("%s%d", protocol.PrefixIn, i)))
	}
	register(9, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.PrefixADC+"1", float64(u16(r))/1000.0) })
	register(10, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.PrefixADC+"2", float64(u16(r))/1000.0) })
	register(11, fmbXXX, func(p *protocol.Position, r *binary.Reader) { setString(p, protocol.KeyICCID, fmt.Sprint(r.I64())) })
	register(12, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyFuelUsed, float64(u32(r))/1000.0) })
	register(13, fmbXXX, func(p *protocol.Position, r *binary.Reader) {
		p.Set(protocol.KeyFuelConsumption, float64(u16(r))/100.0)
	})
	register(16, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyOdometer, u32(r)) })
	register(17, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set("axisX", s16(r)) })
	register(18, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set("axisY", s16(r)) })
	register(19, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set("axisZ", s16(r)) })
	register(21, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyRSSI, u8(r)) })
	register(24, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Speed = protocol.MpsFromKph(float64(u16(r))) })
	for i, id := range []int{25, 26, 27, 28} {
		key := fmt.Sprintf("bleTemp%d", i+1)
		register(id, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(key, float64(s16(r))/100.0) })
	}
	register(30, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set("faultCount", u8(r)) })
	register(31, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyEngineLoad, u8(r)) })
	register(32, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyCoolantTemp, int(r.I8())) })
	register(36, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyRPM, u16(r)) })
	register(43, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set("milDistance", u16(r)) })
	register(57, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set("hybridBatteryLevel", int(r.I8())) })
	register(66, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyPower, float64(u16(r))/1000.0) })
	register(67, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyBattery, float64(u16(r))/1000.0) })
	register(68, or(fmbXXX, ftXXX), func(p *protocol.Position, r *binary.Reader) { p.Set("batteryCurrent", float64(u16(r))/1000.0) })
	register(70, ftXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyDeviceTemp, float64(s16(r))/10.0) })
	for i, id := range []int{72, 73, 74, 75} {
		key := fmt.Sprintf("%s%d", protocol.PrefixTemp, i+1)
		register(id, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(key, float64(r.I32())/10.0) })
	}
	register(78, anyModel, func(p *protocol.Position, r *binary.Reader) {
		v := r.I64LE()
		if v != 0 {
			p.Set(protocol.KeyDriverUniqueID, fmt.Sprintf("%016X", uint64(v)))
		}
	})
	fmbNot6 := and(fmbXXX, not(fmb6XX))
	register(80, or(fmbNot6, ftXXX), func(p *protocol.Position, r *binary.Reader) { p.Set("dataMode", u8(r)) })
	register(81, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyOBDSpeed, u8(r)) })
	register(82, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyThrottle, u8(r)) })
	register(83, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyFuelUsed, float64(u32(r))/10.0) })
	register(84, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyFuel, float64(u16(r))/10.0) })
	register(85, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyRPM, u16(r)) })
	register(87, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyOBDOdometer, u32(r)) })
	register(89, fmbNot6, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyFuelLevel, u8(r)) })
	register(107, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyFuelUsed, float64(u32(r))/10.0) })
	register(110, fmbXXX, func(p *protocol.Position, r *binary.Reader) {
		p.Set(protocol.KeyFuelConsumption, float64(u16(r))/10.0)
	})
	register(113, or(fmbXXX, ftXXX), func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyBatteryLevel, u8(r)) })
	register(115, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyEngineTemp, float64(s16(r))/10.0) })
	register(152, or(fmbNot6, ftXXX), func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyEnergyLevel, u8(r)) })
	register(389, equals("FMB003"), func(p *protocol.Position, r *binary.Reader) {
		// Java: readUnsignedInt() * 1000 (long arithmetic)
		p.Set(protocol.KeyOBDOdometer, u32(r)*1000)
	})
	register(411, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyEnergyLevel, u8(r)) })
	register(1383, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyEnergy, float64(u16(r))/100.0) })
	for i, id := range []int{701, 702, 703, 704} {
		key := fmt.Sprintf("bleTemp%d", i+1)
		register(id, fmb6XX, func(p *protocol.Position, r *binary.Reader) { p.Set(key, float64(s16(r))/10.0) })
	}
	register(179, anyModel, setBool(protocol.PrefixOut+"1"))
	register(180, anyModel, setBool(protocol.PrefixOut+"2"))
	register(181, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyPDOP, float64(u16(r))/10.0) })
	register(182, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyHDOP, float64(u16(r))/10.0) })
	register(199, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyOdometerTrip, u32(r)) })
	register(200, or(fmbXXX, ftXXX), func(p *protocol.Position, r *binary.Reader) { p.Set("sleepMode", u8(r)) })
	register(205, or(fmbXXX, tatXXX), func(p *protocol.Position, r *binary.Reader) { p.Set("cid2g", u16(r)) })
	register(206, or(fmbXXX, tatXXX), func(p *protocol.Position, r *binary.Reader) { p.Set("lac", u16(r)) })
	register(236, anyModel, alarmIf(protocol.AlarmGeneral))
	register(239, anyModel, setBool(protocol.KeyIgnition))
	register(240, anyModel, setBool(protocol.KeyMotion))
	register(241, anyModel, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyOperator, u32(r)) })
	register(246, or(fmbXXX, ftXXX), alarmIf(protocol.AlarmTow))
	register(247, fmbXXX, alarmIf(protocol.AlarmAccident))
	register(249, or(fmbXXX, ftXXX), alarmIf(protocol.AlarmJamming))
	register(251, or(fmbXXX, ftXXX), alarmIf(protocol.AlarmIdle))
	register(252, or(fmbXXX, ftXXX), alarmIf(protocol.AlarmPowerCut))
	register(253, anyModel, func(p *protocol.Position, r *binary.Reader) {
		switch r.U8() {
		case 1:
			p.AddAlarm(protocol.AlarmAcceleration)
		case 2:
			p.AddAlarm(protocol.AlarmBraking)
		case 3:
			p.AddAlarm(protocol.AlarmCornering)
		}
	})
	register(175, or(fmbXXX, ftXXX), func(p *protocol.Position, r *binary.Reader) {
		if r.U8() > 0 {
			p.AddAlarm(protocol.AlarmGeofenceEnter)
		} else {
			p.AddAlarm(protocol.AlarmGeofenceExit)
		}
	})
	register(636, or(fmbXXX, tatXXX), func(p *protocol.Position, r *binary.Reader) { p.Set("cid4g", u32(r)) })
	register(662, fmbXXX, setBool(protocol.KeyDoor))
	register(800, ftXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(protocol.KeyPower, float64(u32(r))/1000.0) })
	for i := 0; i < 6; i++ {
		key := fmt.Sprintf("tempProbe%d", i+1)
		register(10644+i, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(key, float64(s16(r))/100.0) })
	}
	for i := 0; i < 4; i++ {
		key := fmt.Sprintf("eyeTemp%d", i+1)
		register(10800+i, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(key, float64(s16(r))/100.0) })
		roll := fmt.Sprintf("eyeRoll%d", i+1)
		register(10832+i, fmbXXX, func(p *protocol.Position, r *binary.Reader) { p.Set(roll, s16(r)) })
	}
}

// setString mirrors ExtendedModel.set(String, String): empty values are ignored.
func setString(p *protocol.Position, key, v string) {
	if v != "" {
		p.Set(key, v)
	}
}
