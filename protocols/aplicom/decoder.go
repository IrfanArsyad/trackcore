package aplicom

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.AplicomProtocolDecoder@45ae7321.
// Modifications: buffer underflows (upstream IndexOutOfBoundsException)
// reject the frame with protocol.ErrInvalidFrame; speeds are stored in m/s;
// attribute value types follow the Java boxing (Integer -> int, Long ->
// int64, Double -> float64).

import (
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
	"trackcore/internal/protocol/checksum"
	"trackcore/protocols/internal/groupb"
)

const (
	imeiBaseTC65V20  = 0x1437207000000
	imeiBaseTC65V28  = 358244010000000
	imeiBaseTC65iV11 = 0x14143B4000000

	defaultSelectorD = 0x0002fC
	defaultSelectorE = 0x007ffc
	defaultSelectorF = 0x0007fd

	eventData = 119
)

func validateImei(imei int64) bool { return checksum.Luhn(imei/10) == imei%10 }

func imeiFromUnitID(unitID int64) int64 {
	if unitID == 0 {
		return 0
	}
	imei := imeiBaseTC65iV11 + unitID
	if validateImei(imei) {
		return imei
	}
	imei = imeiBaseTC65V28 + ((unitID + 0xA8180) & 0xFFFFFF)
	if validateImei(imei) {
		return imei
	}
	imei = imeiBaseTC65V20 + unitID
	if validateImei(imei) {
		return imei
	}
	return unitID
}

type decoder struct {
	r   *binary.Reader
	s   *protocol.Session
	p   *protocol.Position
	dev bool // device time set
}

// Decode implements protocol.Adapter (AplicomProtocolDecoder.decode).
func (a *Adapter) Decode(frame []byte, s *protocol.Session) (*protocol.Result, error) {
	r := binary.NewReader(frame)
	proto := r.U8()
	version := r.U8()
	var imei string
	if version&0x80 != 0 {
		imei = strconv.FormatInt(int64(r.U32())<<24|int64(r.U24()), 10)
	} else {
		imei = strconv.FormatInt(imeiFromUnitID(int64(r.U24())), 10)
	}
	r.U16() // length
	selector := defaultSelectorD
	switch proto {
	case 'E':
		selector = defaultSelectorE
	case 'F':
		selector = defaultSelectorF
	}
	if version&0x40 != 0 {
		selector = int(r.U24())
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	res := &protocol.Result{Identify: imei, AckPolicy: protocol.AckNone}
	d := &decoder{r: r, s: s, p: &protocol.Position{UniqueID: imei, Attributes: map[string]any{}}}
	event := int(r.U8())
	d.p.Set(protocol.KeyEvent, event)
	d.p.Set("eventInfo", int(r.U8()))
	switch proto {
	case 'D':
		d.decodeD(selector, event)
	case 'E':
		d.decodeE(selector)
	case 'H':
		d.decodeH(selector)
	case 'F':
		d.decodeF(selector)
	default:
		if err := r.Err(); err != nil {
			return nil, err
		}
		return res, nil
	}
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("aplicom %c: %w", proto, err)
	}
	res.Positions = []protocol.Position{*d.p}
	return res, nil
}

func unixTime(sec uint32) time.Time { return time.Unix(int64(sec), 0).UTC() }

func (d *decoder) lastLocation(t *time.Time) { groupb.LastLocation(d.p, t) }

func (d *decoder) decodeEventData(event int) {
	r, p := d.r, d.p
	switch event {
	case 2, 40:
		r.U8()
	case 9:
		r.U24()
	case 31, 32:
		r.U16()
	case 38:
		r.Skip(4 * 9)
	case 113:
		r.U32()
		r.U8()
	case 119:
		n := r.Remaining()
		if n > 1024 {
			n = 1024
		}
		groupb.SetString(p, "eventData", hex.EncodeToString(r.Rest()[:n]))
	case 121, 142:
		r.U64()
	case 130:
		r.U32() // incorrect
	case 188:
		d.decodeEB()
	}
}

func (d *decoder) decodeCanData() {
	r, p := d.r, d.p
	r.U24() // packet identifier
	p.Set(protocol.KeyVersionFw, int(r.U8()))
	count := int(r.U8())
	r.U8()  // batch count
	r.U16() // selector bit
	r.U32() // timestamp
	r.Skip(8)
	values := make([]*binary.Reader, 0, min(count, r.Remaining()/8+1))
	for i := 0; i < count && r.Err() == nil; i++ {
		values = append(values, r.Sub(8))
	}
	for _, v := range values {
		if r.Err() != nil || v.Err() != nil {
			return
		}
		switch r.I32() {
		case 0x20D:
			p.Set(protocol.KeyRPM, int(v.I16LE()))
			p.Set("dieselTemperature", float64(v.I16LE())/10.0)
			p.Set("batteryVoltage", float64(v.I16LE())/100.0)
			p.Set("supplyAirTempDep1", float64(v.I16LE())/10.0)
		case 0x30D:
			p.Set("activeAlarm", hex.EncodeToString(v.Rest()))
		case 0x40C:
			p.Set("airTempDep1", float64(v.I16LE())/10.0)
			p.Set("airTempDep2", float64(v.I16LE())/10.0)
		case 0x40D:
			p.Set("coldUnitState", hex.EncodeToString(v.Rest()))
		case 0x50C:
			p.Set("defrostTempDep1", float64(v.I16LE())/10.0)
			p.Set("defrostTempDep2", float64(v.I16LE())/10.0)
		case 0x50D:
			p.Set("condenserPressure", float64(v.I16LE())/10.0)
			p.Set("suctionPressure", float64(v.I16LE())/10.0)
		case 0x58C:
			v.I8()
			v.I16() // index
			switch v.I8() {
			case 0x01:
				p.Set("setpointZone1", float64(v.I32LE())/10.0)
			case 0x02:
				p.Set("setpointZone2", float64(v.I32LE())/10.0)
			case 0x05:
				p.Set("unitType", int(v.I32LE()))
			case 0x13:
				p.Set("dieselHours", int(v.I32LE()/60/60))
			case 0x14:
				p.Set("electricHours", int(v.I32LE()/60/60))
			case 0x17:
				p.Set("serviceIndicator", int(v.I32LE()))
			case 0x18:
				p.Set("softwareVersion", float64(v.I32LE())/100.0)
			}
		default:
			// upstream logs "Aplicom CAN decoding error" and continues
		}
	}
}

func (d *decoder) decodeD(selector, event int) {
	r, p := d.r, d.p
	if selector&0x0008 != 0 {
		p.Valid = r.U8()&0x40 != 0
	} else {
		d.lastLocation(nil)
	}
	if selector&0x0004 != 0 {
		p.DeviceTime = unixTime(r.U32())
		d.dev = true
	}
	if selector&0x0008 != 0 {
		p.FixTime = unixTime(r.U32())
		if !d.dev {
			p.DeviceTime = p.FixTime
		}
		p.Latitude = float64(r.I32()) / 1000000.0
		p.Longitude = float64(r.I32()) / 1000000.0
		p.Set(protocol.KeySatellitesVisible, int(r.U8()))
	}
	if selector&0x0010 != 0 {
		p.Speed = protocol.MpsFromKph(float64(r.U8()))
		p.Set("maximumSpeed", int(r.U8()))
		p.Course = float64(r.U8()) * 2.0
	}
	if selector&0x0040 != 0 {
		p.Set(protocol.KeyInput, int(r.U8()))
	}
	if selector&0x0020 != 0 {
		for i := 1; i <= 4; i++ {
			p.Set(protocol.PrefixADC+strconv.Itoa(i), int(r.U16()))
		}
	}
	if selector&0x8000 != 0 {
		p.Set(protocol.KeyPower, float64(r.U16())/1000.0)
		p.Set(protocol.KeyBattery, float64(r.U16())/1000.0)
	}
	if selector&0x10000 != 0 { // pulse rate 1
		r.U16()
		r.U32()
	}
	if selector&0x20000 != 0 { // pulse rate 2
		r.U16()
		r.U32()
	}
	if selector&0x0080 != 0 {
		p.Set("trip1", int64(r.U32()))
	}
	if selector&0x0100 != 0 {
		p.Set("trip2", int64(r.U32()))
	}
	if selector&0x0040 != 0 {
		p.Set(protocol.KeyOutput, int(r.U8()))
	}
	if selector&0x0200 != 0 {
		// upstream concatenates two decimal strings
		hi := strconv.FormatInt(int64(r.U16())<<32, 10)
		p.Set(protocol.KeyDriverUniqueID, hi+strconv.FormatUint(uint64(r.U32()), 10))
	}
	if selector&0x0400 != 0 {
		r.U8() // keypad
	}
	if selector&0x0800 != 0 {
		p.Altitude = float64(r.I16())
	}
	if selector&0x2000 != 0 {
		r.U16() // snapshot counter
	}
	if selector&0x4000 != 0 {
		r.Skip(8) // state flags
	}
	if selector&0x80000 != 0 {
		r.Skip(11) // cell info
	}
	if selector&0x1000 != 0 {
		d.decodeEventData(event)
	}
	if d.s.BoolOption("can", false) && r.Remaining() > 0 && selector&0x1000 != 0 && event == eventData {
		d.decodeCanData()
	}
}

// javaTrim is String.trim (strips chars <= ' ').
func javaTrim(s string) string {
	return strings.TrimFunc(s, func(c rune) bool { return c <= ' ' })
}

func (d *decoder) ascii(n int) string { return javaTrim(binary.ASCII(d.r.Read(n))) }

func (d *decoder) decodeE(selector int) {
	r, p := d.r, d.p
	if selector&0x0008 != 0 {
		p.Set("tachographEvent", int(r.U16()))
	}
	if selector&0x0004 != 0 {
		t := unixTime(r.U32())
		d.lastLocation(&t)
	} else {
		d.lastLocation(nil)
	}
	if selector&0x0010 != 0 {
		var b [6]int
		for i := range b {
			b[i] = int(r.U8())
		}
		m, h := int(r.I8()), int(r.I8())
		p.Set("tachographTime", fmt.Sprintf("%ds %dm %dh %dM %dD %dY %dm %dh", b[0], b[1], b[2], b[3], b[4], b[5], m, h))
	}
	p.Set("workState", int(r.U8()))
	p.Set("driver1State", int(r.U8()))
	p.Set("driver2State", int(r.U8()))
	if selector&0x0020 != 0 {
		p.Set("tachographStatus", int(r.U8()))
	}
	if selector&0x0040 != 0 {
		p.Set(protocol.KeyOBDSpeed, float64(r.U16())/256.0)
	}
	if selector&0x0080 != 0 {
		p.Set(protocol.KeyOBDOdometer, int64(r.U32())*5)
	}
	if selector&0x0100 != 0 {
		p.Set(protocol.KeyOdometerTrip, int64(r.U32())*5)
	}
	if selector&0x8000 != 0 {
		p.Set("kFactor", javaDouble(float64(r.U16())/1000.0)+" pulses/m")
	}
	if selector&0x0200 != 0 {
		p.Set(protocol.KeyRPM, float64(r.U16())*0.125)
	}
	if selector&0x0400 != 0 {
		p.Set("extraInfo", int(r.U16()))
	}
	if selector&0x0800 != 0 {
		groupb.SetString(p, protocol.KeyVIN, d.ascii(18))
	}
	if selector&0x2000 != 0 {
		r.U8() // card 1 type
		r.U8() // card 1 country code
		groupb.SetString(p, "card1", d.ascii(20))
	}
	if selector&0x4000 != 0 {
		r.U8() // card 2 type
		r.U8() // card 2 country code
		groupb.SetString(p, "card2", d.ascii(20))
	}
	if selector&0x10000 != 0 {
		count := int(r.U8())
		for i := 1; i <= count && r.Err() == nil; i++ {
			groupb.SetString(p, "driver"+strconv.Itoa(i), d.ascii(22))
			p.Set("driverTime"+strconv.Itoa(i), int64(r.U32()))
		}
	}
}

func (d *decoder) decodeH(selector int) {
	r, p := d.r, d.p
	if selector&0x0004 != 0 {
		t := unixTime(r.U32())
		d.lastLocation(&t)
	} else {
		d.lastLocation(nil)
	}
	if selector&0x0040 != 0 {
		r.U32() // reset time
	}
	if selector&0x2000 != 0 {
		r.U16() // snapshot counter
	}
	index := 1
	for r.Remaining() > 0 && r.Err() == nil {
		h := "h" + strconv.Itoa(index)
		p.Set(h+"Index", int(r.U8()))
		r.U16() // length
		n := int(r.U8())
		m := int(r.U8())
		p.Set(h+"XLength", n)
		p.Set(h+"YLength", m)
		if selector&0x0008 != 0 {
			p.Set(h+"XType", int(r.U8()))
			p.Set(h+"YType", int(r.U8()))
			p.Set(h+"Parameters", int(r.U8()))
		}
		percentage := selector&0x0020 != 0
		var data strings.Builder
		for i := 0; i < n*m && r.Err() == nil; i++ {
			if percentage {
				data.WriteString(javaDouble(float64(r.U8()) * 0.5))
				data.WriteString("% ")
			} else {
				data.WriteString(strconv.Itoa(int(r.U16())))
				data.WriteByte(' ')
			}
		}
		groupb.SetString(p, h+"Data", javaTrim(data.String()))
		p.Set(h+"Total", int64(r.U32()))
		if selector&0x0010 != 0 {
			k := int(r.U8())
			limits := func(count int) string {
				var sb strings.Builder
				for i := 1; i < count && r.Err() == nil; i++ {
					switch k {
					case 1:
						sb.WriteString(strconv.Itoa(int(r.I8())))
						sb.WriteByte(' ')
					case 2:
						sb.WriteString(strconv.Itoa(int(r.I16())))
						sb.WriteByte(' ')
					}
				}
				return javaTrim(sb.String())
			}
			groupb.SetString(p, h+"XLimits", limits(n))
			groupb.SetString(p, h+"YLimits", limits(m))
		}
		index++
	}
}

func (d *decoder) decodeEB() {
	r, p := d.r, d.p
	if r.I8() != 'E' || r.I8() != 'B' {
		return
	}
	p.Set(protocol.KeyVersionFw, int(r.U8()))
	p.Set(protocol.KeyEvent, int(r.U16()))
	p.Set("dataValidity", int(r.U8()))
	p.Set("towed", int(r.U8()))
	r.U16() // length
	for r.Remaining() > 0 && r.Err() == nil {
		r.U8() // towed position
		typ := r.U8()
		length := int(r.U8())
		end := r.Offset() + length
		switch typ {
		case 0x01:
			p.Set("brakeFlags", hex.EncodeToString(r.Read(length)))
		case 0x02:
			p.Set("wheelSpeed", float64(r.U16())/256.0)
			p.Set("wheelSpeedDifference", float64(r.U16())/256.0-125.0)
			p.Set("lateralAcceleration", float64(r.U8())/10.0-12.5)
			p.Set("vehicleSpeed", float64(r.U16())/256.0)
		case 0x03:
			p.Set(protocol.KeyAxleWeight, int(r.U16())*2)
		case 0x04:
			p.Set("tirePressure", int(r.U8())*10)
			p.Set("pneumaticPressure", int(r.U8())*5)
		case 0x05:
			p.Set("brakeLining", float64(r.U8())*0.4)
			p.Set("brakeTemperature", int(r.U8())*10)
		case 0x06:
			p.Set(protocol.KeyOdometer, int64(r.U32())*5)
			p.Set(protocol.KeyOdometerTrip, int64(r.U32())*5)
			p.Set(protocol.KeyOdometerService, (int64(r.U32())-2105540607)*5)
		case 0x0A:
			p.Set("absStatusCounter", int(r.U16()))
			p.Set("atvbStatusCounter", int(r.U16()))
			p.Set("vdcActiveCounter", int(r.U16()))
		case 0x0B:
			p.Set("brakeMinMaxData", hex.EncodeToString(r.Read(length)))
		case 0x0C:
			p.Set("missingPgn", hex.EncodeToString(r.Read(length)))
		case 0x0D:
			r.U8()
			p.Set("towedDetectionStatus", int64(r.U32()))
			r.Skip(17) // vin
		}
		if r.Err() == nil {
			r.Seek(end)
		}
	}
}

func (d *decoder) decodeF(selector int) {
	r, p := d.r, d.p
	var deviceTime *time.Time
	if selector&0x0004 != 0 {
		t := unixTime(r.U32())
		deviceTime = &t
	}
	d.lastLocation(deviceTime)
	r.U8() // data validity
	if selector&0x0008 != 0 {
		p.Set(protocol.KeyRPM, int(r.U16()))
		p.Set("rpmMax", int(r.U16()))
		p.Set("rpmMin", int(r.U16()))
	}
	if selector&0x0010 != 0 {
		p.Set(protocol.KeyEngineTemp, int(r.I16()))
		p.Set("engineTempMax", int(r.I16()))
		p.Set("engineTempMin", int(r.I16()))
	}
	if selector&0x0020 != 0 {
		p.Set(protocol.KeyHours, protocol.MsFromHours(float64(r.U32())))
		p.Set("serviceDistance", int(r.I32()))
		p.Set("driverActivity", int(r.U8()))
		p.Set(protocol.KeyThrottle, int(r.U8()))
		p.Set(protocol.KeyFuel, int(r.U8()))
	}
	if selector&0x0040 != 0 {
		p.Set(protocol.KeyFuelUsed, int64(r.U32()))
	}
	if selector&0x0080 != 0 {
		p.Set(protocol.KeyOdometer, int64(r.U32()))
	}
	if selector&0x0100 != 0 {
		p.Set(protocol.KeyOBDSpeed, int(r.U8()))
		p.Set("speedMax", int(r.U8()))
		p.Set("speedMin", int(r.U8()))
		p.Set("hardBraking", int(r.U8()))
	}
	if selector&0x0200 != 0 {
		p.Set("tachographSpeed", int(r.U8()))
		p.Set("driver1State", int(r.U8()))
		p.Set("driver2State", int(r.U8()))
		p.Set("tachographStatus", int(r.U8()))
		p.Set("overspeedCount", int(r.U8()))
	}
	if selector&0x0800 != 0 {
		p.Set(protocol.KeyHours, float64(r.U32())/20.0)
		p.Set(protocol.KeyRPM, float64(r.U16())*0.125)
		p.Set(protocol.KeyOBDSpeed, float64(r.U16())/256.0)
		p.Set(protocol.KeyFuelUsed, float64(r.U32())*0.5)
		p.Set(protocol.KeyFuel, float64(r.U8())*0.4)
	}
	if selector&0x1000 != 0 {
		p.Set("ambientTemperature", float64(r.U16())*0.03125-273)
		r.U16() // fuel rate
		p.Set("fuelEconomy", float64(r.U16())/512.0)
		p.Set(protocol.KeyFuelConsumption, float64(r.U32())/1000.0)
		r.U8() // pto drive engagement
	}
	if selector&0x2000 != 0 {
		r.Skip(int(r.U8())) // driver identification
	}
	if selector&0x4000 != 0 {
		p.Set("torque", int(r.U8()))
		p.Set("brakePressure1", int(r.U8())*8)
		p.Set("brakePressure2", int(r.U8())*8)
		p.Set("grossWeight", int(r.U16())*10)
		p.Set("exhaustFluid", float64(r.U8())*0.4)
		r.U8() // retarder torque mode
		p.Set("retarderTorque", int(r.U8()))
		p.Set("retarderSelection", float64(r.U8())*0.4)
		r.Skip(8 * 4) // tell tale status blocks 1-4
	}
	if selector&0x8000 != 0 {
		p.Set("parkingBrakeStatus", int(r.U8()))
		p.Set("doorStatus", int(r.U8()))
		r.Skip(8) // status per door
		p.Set("alternatorStatus", int(r.U8()))
		p.Set("selectedGear", int(r.U8()))
		p.Set("currentGear", int(r.U8()))
		r.Skip(4 * 2) // air suspension pressure
	}
	if selector&0x0400 != 0 {
		count := int(r.U8())
		for i := 0; i < count && r.Err() == nil; i++ {
			p.Set("axle"+strconv.Itoa(i), int(r.U16()))
		}
	}
}

// javaDouble renders v like java.lang.Double.toString.
func javaDouble(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Infinity"
	case math.IsInf(v, -1):
		return "-Infinity"
	case v == 0:
		if math.Signbit(v) {
			return "-0.0"
		}
		return "0.0"
	}
	a := math.Abs(v)
	if a >= 1e-3 && a < 1e7 {
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s
	}
	s := strconv.FormatFloat(v, 'e', -1, 64) // d.ddde+XX
	mant, exp, _ := strings.Cut(s, "e")
	if !strings.Contains(mant, ".") {
		mant += ".0"
	}
	e, _ := strconv.Atoi(exp)
	return mant + "E" + strconv.Itoa(e)
}
