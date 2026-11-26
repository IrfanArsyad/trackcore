// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt808ProtocolDecoder@45ae7321
// (decodeAlarm, decodeObdRt, decodeExtension, decodeCoordinates,
// decodeCustomDouble, decodeLocation, decodeLocation2, decodeLocationBatch)
// and the static org.traccar.protocol.Jt600ProtocolDecoder.decodeBinaryLocation@45ae7321.

package jt808

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

func (d *decoder) decodeAlarm(p *protocol.Position, value uint64) {
	model := d.model
	switch {
	case padlockModels[model]:
		if check(value, 0) || check(value, 4) {
			p.AddAlarm(protocol.AlarmRemoving)
		}
		if check(value, 1) {
			p.AddAlarm(protocol.AlarmTampering)
		}
	case aovxModels[model]:
		if check(value, 16) {
			p.AddAlarm(protocol.AlarmMovement)
		}
	default:
		if check(value, 0) {
			p.AddAlarm(protocol.AlarmSOS)
		}
		if check(value, 1) {
			p.AddAlarm(protocol.AlarmOverspeed)
		}
		if check(value, 2) {
			p.AddAlarm(protocol.AlarmFatigueDriving)
		}
		if check(value, 5) || check(value, 6) {
			p.AddAlarm(protocol.AlarmGPSAntennaCut)
		}
		if check(value, 4) || check(value, 9) || check(value, 10) || check(value, 11) {
			p.AddAlarm(protocol.AlarmFault)
		}
		if check(value, 7) || check(value, 18) {
			p.AddAlarm(protocol.AlarmLowBattery)
		}
		if check(value, 8) {
			p.AddAlarm(protocol.AlarmPowerOff)
		}
		if check(value, 15) {
			p.AddAlarm(protocol.AlarmVibration)
		}
		if check(value, 16) || check(value, 17) {
			p.AddAlarm(protocol.AlarmTampering)
		}
		if check(value, 19) {
			p.AddAlarm(protocol.AlarmParking)
		}
		if check(value, 20) {
			p.AddAlarm(protocol.AlarmGeofence)
		}
		if check(value, 26) {
			p.AddAlarm(protocol.AlarmGeneral)
		}
		if check(value, 28) {
			p.AddAlarm(protocol.AlarmMovement)
		}
		if check(value, 29) || check(value, 30) {
			if model != "VL300" {
				p.AddAlarm(protocol.AlarmAccident)
			}
		}
	}
}

// decodeObdRt ports Jt808ProtocolDecoder.decodeObdRt ("$OBD-RT,..." CSV).
func decodeObdRt(p *protocol.Position, data string) error {
	values := javaSplit(data, ",")
	if len(values) < 13 {
		return errMalformed // ArrayIndexOutOfBoundsException upstream
	}
	type field struct {
		key     string
		integer bool
	}
	fields := []field{
		{protocol.KeyPower, false},
		{protocol.KeyRPM, false},
		{protocol.KeyOBDSpeed, false},
		{protocol.KeyThrottle, false},
		{protocol.KeyEngineLoad, false},
		{protocol.KeyCoolantTemp, true},
		{protocol.KeyFuelConsumption, false}, // instant
		{protocol.KeyFuelConsumption, false}, // average
		{protocol.KeyOdometerTrip, false},
		{protocol.KeyOBDOdometer, false},
		{"tripFuelUsed", false},
		{protocol.KeyFuelUsed, false},
	}
	for i, f := range fields {
		v := values[i+1]
		if v == "" {
			continue
		}
		if f.integer {
			n, err := parseInt(v)
			if err != nil {
				return err
			}
			p.Set(f.key, n)
			continue
		}
		x, err := parseDouble(v)
		if err != nil {
			return err
		}
		p.Set(f.key, x)
	}
	return nil
}

func (d *decoder) decodeExtension(p *protocol.Position, r *binary.Reader, endIndex int) {
	for r.Err() == nil && r.Offset() < endIndex {
		typ := int(r.U8())
		length := int(r.U8())
		switch typ {
		case 0x01:
			p.Set(protocol.KeyOdometer, int64(r.U32())*100)
		case 0x02:
			p.Set(protocol.KeyFuel, float64(r.U16())/10.0)
		case 0x03:
			p.Set(protocol.KeyOBDSpeed, float64(r.U16())/10.0)
		case 0x56:
			r.U8() // power level
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		case 0x61:
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		case 0x69:
			p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		case 0x80:
			p.Set(protocol.KeyOBDSpeed, int(r.U8()))
		case 0x81:
			p.Set(protocol.KeyRPM, int(r.U16()))
		case 0x82:
			p.Set(protocol.KeyPower, float64(r.U16())/10.0)
		case 0x83:
			p.Set(protocol.KeyEngineLoad, int(r.U8()))
		case 0x84:
			p.Set(protocol.KeyCoolantTemp, int(r.U8())-40)
		case 0x85:
			p.Set(protocol.KeyFuelConsumption, int(r.U16()))
		case 0x86:
			p.Set("intakeTemp", int(r.U8())-40)
		case 0x87:
			p.Set("intakeFlow", int(r.U16()))
		case 0x88:
			p.Set("intakePressure", int(r.U8()))
		case 0x89:
			p.Set(protocol.KeyThrottle, int(r.U8()))
		case 0x8B:
			setString(p, protocol.KeyVIN, latin1(r.Read(17)))
		case 0x8C:
			p.Set(protocol.KeyOBDOdometer, int64(r.U32())*100)
		case 0x8D:
			p.Set(protocol.KeyOdometerTrip, int64(r.U16())*1000)
		case 0x8E:
			p.Set(protocol.KeyFuel, int(r.U8()))
		case 0xA0:
			codes := latin1(r.Read(length))
			setString(p, protocol.KeyDTCs, strings.ReplaceAll(codes, ",", " "))
		case 0xCC:
			setString(p, protocol.KeyICCID, latin1(r.Read(20)))
		default:
			r.Skip(length)
		}
	}
}

func (d *decoder) decodeCoordinates(p *protocol.Position, r *binary.Reader) {
	status := uint64(uint32(r.I32()))
	model := d.model

	p.Set(protocol.KeyIgnition, check(status, 0))
	if model == "G1C Pro" {
		p.Set(protocol.KeyMotion, check(status, 4))
	}
	p.Set(protocol.KeyBlocked, check(status, 10))
	if model == "MV810G" || model == "MV710G" {
		p.Set(protocol.KeyDoor, check(status, 16))
	}
	p.Set(protocol.KeyCharge, check(status, 26))

	p.Valid = check(status, 1)

	lat := float64(r.U32()) / 1000000.0
	lon := float64(r.U32()) / 1000000.0
	if check(status, 2) {
		p.Latitude = -lat
	} else {
		p.Latitude = lat
	}
	if check(status, 3) {
		p.Longitude = -lon
	} else {
		p.Longitude = lon
	}
}

func decodeCustomDouble(r *binary.Reader) float64 {
	b1 := int(r.I8())
	b2 := int(r.U8())
	sign := 1
	if b1 != 0 {
		sign = b1 / abs(b1)
	}
	return float64(sign) * (float64(abs(b1)) + float64(b2)/255.0)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func cell(mcc, mnc int, lac int64, cid int64, rssi int) protocol.CellTower {
	return protocol.CellTower{MCC: mcc, MNC: mnc, LAC: lac, CellID: cid, Signal: rssi}
}

func wifi(mac string, rssi int) protocol.WifiAccessPoint {
	return protocol.WifiAccessPoint{MAC: mac, Signal: rssi}
}

func (d *decoder) decodeLocation(r *binary.Reader) (*protocol.Position, error) {
	p := d.newPosition()
	model := d.model
	isAovx := aovxModels[model]

	d.decodeAlarm(p, uint64(r.U32()))
	d.decodeCoordinates(p, r)

	p.Altitude = float64(r.I16())
	p.Speed = protocol.MpsFromKph(float64(r.U16()) / 10.0)
	p.Course = float64(r.U16())
	setTime(p, readDate(r, d.loc))

	if r.Remaining() == 20 {
		r.Skip(4) // remaining battery and mileage
		p.Set(protocol.KeyOdometer, int64(r.U32())*1000)
		p.Set(protocol.KeyBattery, float64(r.U16())/10.0)
		r.U32() // area id
		p.Set(protocol.KeyRSSI, int(r.U8()))
		r.Skip(3) // reserved
		return p, r.Err()
	}

	var network protocol.Network

	for r.Err() == nil && r.Remaining() > 2 {
		subtype := int(r.U8())
		length := int(r.U8())
		endIndex := r.Offset() + length
		if endIndex > r.Len() {
			break
		}
		if err := d.decodeLocationItem(p, r, subtype, length, &endIndex, isAovx, &network); err != nil {
			return nil, err
		}
		r.Seek(endIndex)
	}

	if len(network.CellTowers) > 0 || len(network.WifiPoints) > 0 {
		p.Network = &network
	}
	return p, r.Err()
}

func (d *decoder) decodeLocationItem(p *protocol.Position, r *binary.Reader, subtype, length int, endIndex *int,
	isAovx bool, network *protocol.Network) error {
	model := d.model
	switch subtype {
	case 0x01:
		p.Set(protocol.KeyOdometer, int64(r.U32())*100)
	case 0x02:
		fuel := uint64(r.U16())
		if check(fuel, 15) {
			p.Set(protocol.KeyFuel, int(binary.To(fuel, 15)))
		} else {
			p.Set(protocol.KeyFuel, float64(fuel)/10.0)
		}
	case 0x06:
		p.Set(protocol.KeyBatteryLevel, int(r.U8()))
	case 0x0B:
		decodeLock(p, r, length)
	case 0x14:
		p.Set("videoAlarm", int64(r.U32()))
	case 0x25:
		p.Set(protocol.KeyInput, int64(r.U32()))
	case 0x2B, 0xA7:
		p.Set(protocol.PrefixADC+"1", float64(r.U16())/100.0)
		p.Set(protocol.PrefixADC+"2", float64(r.U16())/100.0)
	case 0x30:
		p.Set(protocol.KeyRSSI, int(r.U8()))
	case 0x31:
		p.Set(protocol.KeySatellites, int(r.U8()))
	case 0x33:
		if length == 1 {
			p.Set("mode", int(r.U8()))
		} else {
			stringValue := latin1(r.Read(length))
			if strings.HasPrefix(stringValue, "*M00") {
				if len(stringValue) < 15 {
					return errMalformed // StringIndexOutOfBoundsException upstream
				}
				lockStatus := stringValue[8:15]
				v, err := parseInt(lockStatus[2:5])
				if err != nil {
					return err
				}
				p.Set(protocol.KeyBattery, float64(v)/100.0)
			}
		}
	case 0x51:
		if length == 2 || length == 16 {
			for i := 1; i <= length/2; i++ {
				value := uint64(r.U16())
				if value != 0xffff {
					if check(value, 15) {
						p.Set(protocol.PrefixTemp+strconv.Itoa(i), -float64(binary.To(value, 15))/10.0)
					} else {
						p.Set(protocol.PrefixTemp+strconv.Itoa(i), float64(value)/10.0)
					}
				}
			}
		}
	case 0x56:
		p.Set(protocol.KeyBatteryLevel, int(r.U8())*10)
		r.U8() // reserved
	case 0x57:
		alarm := uint64(r.U16())
		if check(alarm, 8) {
			p.AddAlarm(protocol.AlarmAcceleration)
		}
		if check(alarm, 9) {
			p.AddAlarm(protocol.AlarmBraking)
		}
		if check(alarm, 10) {
			p.AddAlarm(protocol.AlarmCornering)
		}
		r.U16() // external switch state
		alarm = uint64(r.U32())
		if model == "MV810G" || model == "MV710G" {
			if check(alarm, 16) {
				p.AddAlarm(protocol.AlarmDoor)
			}
		}
	case 0x60:
		event := int(r.U16())
		p.Set(protocol.KeyEvent, event)
		if event >= 0x0061 && event <= 0x0066 {
			r.Skip(6) // lock id
			setString(p, protocol.KeyDriverUniqueID, latin1(r.Read(8)))
		}
	case 0x63:
		for i := 1; i <= length/11; i++ {
			n := strconv.Itoa(i)
			setString(p, "lock"+n+"Id", hexDump(r.Read(6)))
			p.Set("lock"+n+"Battery", float64(r.U16())/1000.0)
			p.Set("lock"+n+"Seal", r.U8() == 0x31)
			r.U8() // physical state
			r.U8() // rssi
		}
	case 0x64, 0x65:
		r.U32() // alarm serial number
		r.U8()  // alarm status
		key := "dmsAlarm"
		if subtype == 0x64 {
			key = "adasAlarm"
		}
		p.Set(key, int(r.U8()))
		if length >= 47 {
			r.Seek(*endIndex - 16)
			setString(p, "alarmLabel", hexDump(r.Read(16)))
		}
	case 0x67:
		setString(p, "password", latin1(r.Read(8)))
	case 0x70:
		r.U32() // alarm serial number
		r.U8()  // alarm status
		switch r.U8() {
		case 0x01:
			p.AddAlarm(protocol.AlarmAcceleration)
		case 0x02:
			p.AddAlarm(protocol.AlarmBraking)
		case 0x03:
			p.AddAlarm(protocol.AlarmCornering)
		case 0x16:
			p.AddAlarm(protocol.AlarmAccident)
		}
	case 0x68:
		p.Set(protocol.KeyBatteryLevel, float64(r.U16())/100.0)
	case 0x69:
		p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
	case 0x77:
		for r.Err() == nil && r.Offset() < *endIndex {
			tire := "tire" + strconv.Itoa(int(r.U8()))
			setString(p, tire+"SensorId", hexDump(r.Read(3)))
			p.Set(tire+"Pressure", float64(binary.To(uint64(r.U16()), 10))/40.0)
			p.Set(tire+"Temp", int(r.U8())-50)
			p.Set(tire+"Status", int(r.U8()))
		}
	case 0x80:
		r.U8() // content
		*endIndex = r.Len() - 2
		d.decodeExtension(p, r, *endIndex)
	case 0x82:
		p.Set(protocol.KeyPower, float64(r.U16())/10.0)
	case 0x91:
		p.Set(protocol.KeyBattery, float64(r.U16())/10.0)
		p.Set(protocol.KeyRPM, int(r.U16()))
		p.Set(protocol.KeyOBDSpeed, int(r.U8()))
		p.Set(protocol.KeyThrottle, int(r.U8())*100/255)
		p.Set(protocol.KeyEngineLoad, int(r.U8())*100/255)
		p.Set(protocol.KeyCoolantTemp, int(r.U8())-40)
		r.U16()
		p.Set(protocol.KeyFuelConsumption, float64(r.U16())/100.0)
		r.U16()
		r.U32()
		r.U16()
		p.Set(protocol.KeyFuelUsed, float64(r.U16())/100.0)
	case 0x94:
		if length > 0 {
			setString(p, protocol.KeyVIN, latin1(r.Read(length)))
		}
	case 0xAC:
		p.Set(protocol.KeyOdometer, int64(r.U32()))
	case 0xBC:
		setString(p, "driver", javaTrim(latin1(r.Read(length))))
	case 0xBD:
		setString(p, protocol.KeyDriverUniqueID, latin1(r.Read(length)))
	case 0xD0:
		if check(uint64(r.U32()), 3) {
			p.AddAlarm(protocol.AlarmVibration)
		}
	case 0xD3:
		p.Set(protocol.KeyPower, float64(r.U16())/10.0)
	case 0xD4, 0xE1, 0xE9:
		switch {
		case length == 1:
			batteryLevel := int(r.U8())
			if batteryLevel == 0xff {
				p.Set(protocol.KeyCharge, true)
			} else {
				p.Set(protocol.KeyBatteryLevel, batteryLevel)
			}
		case subtype == 0xE1 && length >= 12 && (length-4)%8 == 0:
			mcc := int(r.U16())
			mnc := int(r.U16())
			for r.Err() == nil && r.Offset() < *endIndex {
				lac := int64(r.U24())
				cid := int64(r.U32())
				rssi := int(r.U8())
				if lac > 0 && lac <= 0xffff && cid <= 0xfffffff {
					network.CellTowers = append(network.CellTowers, cell(mcc, mnc, lac, cid, rssi))
				}
			}
		case subtype == 0xE1 && length == 2:
			p.Set(protocol.KeyPower, float64(r.U16())/10.0)
		default:
			setString(p, protocol.KeyDriverUniqueID, strconv.FormatUint(uint64(r.U32()), 10))
		}
	case 0xD5:
		if length == 2 {
			p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		} else {
			count := int(r.U8())
			for i := 1; i <= count && r.Err() == nil; i++ {
				n := strconv.Itoa(i)
				setString(p, "lock"+n+"Id", hexDump(r.Read(5)))
				setString(p, "lock"+n+"Card", hexDump(r.Read(5)))
				p.Set("lock"+n+"Battery", int(r.U8()))
				status := uint64(r.U16())
				p.Set("lock"+n+"Locked", !check(status, 5))
			}
		}
	case 0xDA:
		if length >= 3 {
			r.U16() // string cut count
			deviceStatus := uint64(r.U8())
			p.Set("string", check(deviceStatus, 0))
			p.Set(protocol.KeyMotion, check(deviceStatus, 2))
			p.Set("cover", check(deviceStatus, 3))
		}
	case 0xE2:
		if model != "DT800" {
			p.Set(protocol.KeyFuel, float64(r.U32())/10.0)
		}
	case 0xE3:
		r.U8() // reserved
		p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
	case 0xE4:
		if r.U8() == 0 {
			p.Set(protocol.KeyCharge, true)
		}
		p.Set(protocol.KeyBatteryLevel, int(r.U8()))
	case 0xE5:
		if length == 1 {
			p.Set(protocol.KeyMotion, r.U8() == 1)
		}
	case 0xE6:
		switch {
		case length >= 7 && peekString(r, 7) == "$OBD-RT":
			if err := decodeObdRt(p, javaUTF8(r.Read(length))); err != nil {
				return err
			}
		case length >= 11 && length%11 == 0:
			for r.Err() == nil && r.Offset() < *endIndex {
				sensorIndex := strconv.Itoa(int(r.U8()))
				r.Skip(6) // mac
				p.Set(protocol.PrefixTemp+sensorIndex, decodeCustomDouble(r))
				p.Set("humidity"+sensorIndex, decodeCustomDouble(r))
			}
		}
	case 0xE7:
		if length == 8 {
			alarm := uint64(r.U16())
			if check(alarm, 0) {
				p.AddAlarm(protocol.AlarmVibration)
			}
			if binary.Between(alarm, 1, 4) != 0 {
				p.AddAlarm(protocol.AlarmSOS)
			}
		}
	case 0xE8:
		if jcModels[model] {
			d.decodeJimiExtended(p, r, *endIndex)
			r.Seek(*endIndex)
		} else {
			p.Set("lockStatus", int(r.U24()))
		}
	case 0xEA:
		if length > 2 {
			r.U8() // extended info type
			for r.Err() == nil && r.Offset()+2 <= *endIndex {
				extendedType := int(r.U8())
				extendedLength := int(r.U8())
				if r.Offset()+extendedLength > *endIndex {
					break
				}
				extendedEndIndex := r.Offset() + extendedLength
				switch extendedType {
				case 0x11:
					p.Set("externalAlarms", int(r.U16()))
					p.Set("alarmThresholdType", int(r.U8()))
					r.U32() // upper threshold
					r.U32() // current value
					r.U32() // lower threshold
				case 0x13:
					p.Set("externalIlluminance", int(r.U16()))
				case 0x14:
					p.Set("externalAirPressure", int(r.U16()))
				case 0x15:
					p.Set("externalHumidity", float64(r.U16())/10.0)
				case 0x16:
					p.Set("externalTemp", float64(r.U16())/10.0-50)
				}
				r.Seek(extendedEndIndex)
			}
		}
	case 0xEB:
		return d.decodeEB(p, r, length, *endIndex, network)
	case 0xED:
		setString(p, protocol.KeyCard, javaTrim(latin1(r.Read(length))))
	case 0xEE:
		if length == 6 {
			p.Set(protocol.KeyRSSI, int(r.U8()))
			p.Set(protocol.KeyPower, float64(r.U16())/1000.0)
			p.Set(protocol.KeyBattery, float64(r.U16())/1000.0)
			p.Set(protocol.KeySatellites, int(r.U8()))
		}
	case 0xF0:
		for r.Err() == nil && *endIndex-r.Offset() >= 13 {
			mcc := int(r.U16())
			mnc := int(r.U16())
			cid := int64(r.U32())
			lac := int64(int32(r.U32()))
			network.CellTowers = append(network.CellTowers, cell(mcc, mnc, lac, cid, int(r.U8())))
		}
	case 0xF1:
		p.Set(protocol.KeyPower, float64(r.U32())/1000.0)
	case 0xF2:
		setString(p, protocol.KeyVersionFw, latin1(r.Read(length)))
	case 0xF3:
		d.decodeF3(p, r, *endIndex, isAovx)
	case 0xEC, 0xF4:
		for r.Err() == nil && r.Offset() < *endIndex {
			mac := macString(r.Read(6))
			network.WifiPoints = append(network.WifiPoints, wifi(mac, int(r.I8())))
		}
	case 0xF5:
		if length == 2 {
			p.Set("illuminance", int(r.U16()))
		}
	case 0xF6:
		switch {
		case !isAovx && length == 2:
			p.Set("airPressure", int(r.U16()))
		case !isAovx && length == 8:
			setString(p, "imei", hexDump(r.Read(length))[1:])
		default:
			event := int(r.U8())
			p.Set(protocol.KeyEvent, event)
			if event == 2 {
				p.Set(protocol.KeyMotion, true)
			}
			mask := uint64(r.U8())
			if check(mask, 0) {
				p.Set("lightSensor", int(r.U16()))
			}
			if check(mask, 1) {
				p.Set(protocol.PrefixTemp+"1", float64(r.I16())/10.0)
			}
			if check(mask, 2) {
				p.Set(protocol.KeyHumidity, float64(r.I16())/10.0)
			}
			if check(mask, 3) {
				x, y, z := r.I16(), r.I16(), r.I16()
				setString(p, protocol.KeyGSensor, fmt.Sprintf("[%d,%d,%d]", x, y, z))
			}
			if check(mask, 4) {
				r.Skip(10) // threshold configuration
			}
			if check(mask, 5) {
				p.Set("airPressure", int(r.U16()))
			}
		}
	case 0xF7:
		switch {
		case length == 2:
			p.Set(protocol.KeyHumidity, float64(r.U16())/10.0)
		case length >= 9:
			r.Skip(length) // apn information
		default:
			p.Set(protocol.KeyBattery, float64(r.U32())/1000.0)
			if length >= 5 {
				batteryStatus := r.U8()
				if batteryStatus == 2 || batteryStatus == 3 {
					p.Set(protocol.KeyCharge, true)
				}
			}
			if length >= 6 {
				p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			}
		}
	case 0xF8:
		switch {
		case isAovx:
			r.U8()    // working mode
			r.Skip(8) // imei
			setString(p, protocol.KeyICCID, hexDump(r.Read(10)))
		case model == "C5" || model == "C5L":
			p.Set(protocol.KeySteps, int(r.U16()))
		default:
			p.Set(protocol.PrefixTemp+"2", float64(r.U16())/10.0-50)
		}
	case 0xF9:
		mask := uint64(r.U16())
		if check(mask, 0) {
			r.Skip(4) // gnss age
		}
		if check(mask, 1) {
			r.Skip(4) // acc on time
		}
		if check(mask, 2) {
			p.Set(protocol.KeyHDOP, float64(r.U16())/10.0)
		}
		if check(mask, 3) {
			r.Skip(6) // gnss time
		}
		if check(mask, 5) {
			r.Skip(8) // sampling and report interval
		}
		if check(mask, 6) {
			p.Set(protocol.PrefixTemp+"3", float64(r.I16())/10.0)
			r.Skip(4) // external temperature thresholds
		}
	case 0xFB:
		setString(p, "container", latin1(r.Read(length)))
	case 0xFC:
		p.Set(protocol.KeyGeofence, int(r.U8()))
	case 0xFE:
		switch length {
		case 1:
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		case 2:
			p.Set(protocol.KeyPower, float64(r.U16())/10.0)
		case 4:
			p.Set(protocol.KeyOdometer, int64(r.U32()))
		default:
			mark := r.U8()
			if mark == 0x7C {
				for r.Err() == nil && r.Offset() < *endIndex {
					extendedType := r.U8()
					extendedLength := int(r.U8())
					if extendedType == 0x01 {
						alarms := uint64(r.U32())
						if check(alarms, 0) {
							p.AddAlarm(protocol.AlarmAcceleration)
						}
						if check(alarms, 1) {
							p.AddAlarm(protocol.AlarmBraking)
						}
						if check(alarms, 2) {
							p.AddAlarm(protocol.AlarmCornering)
						}
						if check(alarms, 3) {
							p.AddAlarm(protocol.AlarmAccident)
						}
						if check(alarms, 4) {
							p.AddAlarm(protocol.AlarmTampering)
						}
					} else {
						r.Skip(extendedLength)
					}
				}
			}
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		}
	}
	return nil
}

// decodeLock ports the shared 0x0B lock block.
func decodeLock(p *protocol.Position, r *binary.Reader, length int) {
	p.Set("lockCommand", int(r.U8()))
	if length >= 5 && length <= 6 {
		p.Set("lockCard", int64(r.U32()))
	} else if length >= 7 {
		setString(p, "lockPassword", latin1(r.Read(6)))
	}
	if length%2 == 0 {
		p.Set("unlockResult", int(r.U8()))
	}
}

// peekString mirrors getCharSequence(readerIndex, n, UTF_8) (out of range throws).
func peekString(r *binary.Reader, n int) string {
	rest := r.Rest()
	if len(rest) < n {
		r.SetErr(errMalformed)
		return ""
	}
	return javaUTF8(rest[:n])
}

// macString renders hexDump with ':' separators ("(..)" -> "$1:" minus the last colon).
func macString(b []byte) string {
	h := hexDump(b)
	var sb strings.Builder
	for i := 0; i+1 < len(h); i += 2 {
		if i > 0 {
			sb.WriteByte(':')
		}
		sb.WriteString(h[i : i+2])
	}
	return sb.String()
}

func (d *decoder) decodeJimiExtended(p *protocol.Position, r *binary.Reader, endIndex int) {
	extendedType := r.U16()
	switch extendedType {
	case 0x2002:
		r.U8() // packet length
		p.Set("uploadMode", int(r.U8()))
		p.Set("buffered", r.U8() == 1)
	case 0x2003:
		r.U8() // packet length
		p.Set(protocol.KeyCharge, r.U8() == 1)
		batteryStatus := int(r.U8())
		if batteryStatus >= 1 && batteryStatus <= 6 {
			p.Set(protocol.KeyBatteryLevel, batteryStatus*100/6)
		}
		p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
		p.Set(protocol.KeyRSSI, int(r.U8()))
		p.Set(protocol.KeyPower, float64(r.U16())/100.0)
	case 0x2005:
		r.U8() // packet length
		for r.Err() == nil && r.Offset() < endIndex {
			statusID := r.U16()
			statusLength := int(r.U8())
			statusEndIndex := r.Offset() + statusLength
			switch statusID {
			case 0x0001:
				p.Set(protocol.KeyBattery, float64(r.U16())/100.0)
			case 0x0002:
				p.Set("dataUsage", int64(r.U32()))
			case 0x0003:
				p.Set(protocol.KeyBatteryLevel, int(r.U8()))
			case 0x0004:
				p.Set(protocol.KeyCharge, r.U8() == 0)
			case 0x0005:
				h := hexDump(r.Read(10))
				if len(h) >= 19 {
					setString(p, protocol.KeyICCID, h[:19])
				}
			case 0x0007:
				p.Set(protocol.KeyHDOP, float64(r.U16())/10.0)
			case 0x2001:
				p.Set(protocol.KeyPower, float64(r.U16())/10.0)
			}
			r.Seek(statusEndIndex)
		}
	case 0x0001:
		p.AddAlarm(protocol.AlarmFault)
	case 0x0400, 0x0412:
		p.AddAlarm(protocol.AlarmAcceleration)
	case 0x0401, 0x0413:
		p.AddAlarm(protocol.AlarmBraking)
	case 0x0402, 0x0414:
		p.AddAlarm(protocol.AlarmCornering)
	case 0x0403:
		p.AddAlarm(protocol.AlarmOverspeed)
	case 0x0405, 0x0416, 0x0417:
		p.AddAlarm(protocol.AlarmAccident)
	case 0x0406:
		p.AddAlarm(protocol.AlarmVibration)
	case 0x0407:
		p.AddAlarm(protocol.AlarmTow)
	case 0x0408:
		p.AddAlarm(protocol.AlarmGeofenceEnter)
	case 0x0409:
		p.AddAlarm(protocol.AlarmGeofenceExit)
	case 0x040C:
		p.AddAlarm(protocol.AlarmDoor)
	case 0x0415:
		p.AddAlarm(protocol.AlarmLaneChange)
	case 0x0C01:
		p.AddAlarm(protocol.AlarmSOS)
	case 0x0C02:
		p.AddAlarm(protocol.AlarmLowPower)
	case 0x0C03:
		p.Set(protocol.KeyIgnition, true)
	case 0x0C04:
		p.Set(protocol.KeyIgnition, false)
	case 0x0C05:
		p.AddAlarm(protocol.AlarmGeneral)
	case 0x0C0E:
		p.AddAlarm(protocol.AlarmPowerCut)
	case 0x0C0F:
		p.AddAlarm(protocol.AlarmLowBattery)
	case 0x0C10:
		p.AddAlarm(protocol.AlarmPowerOff)
	case 0x0C12:
		p.AddAlarm(protocol.AlarmTampering)
	}
}

func (d *decoder) decodeEB(p *protocol.Position, r *binary.Reader, length, endIndex int, network *protocol.Network) error {
	if r.GetU16(r.Offset()) > 200 && (length-3)%5 == 0 {
		mcc := int(r.U16())
		mnc := int(r.U8())
		for r.Err() == nil && r.Offset() < endIndex {
			lac := int64(r.U16())
			cid := int64(r.U16())
			network.CellTowers = append(network.CellTowers, cell(mcc, mnc, lac, cid, int(r.U8())))
		}
		return nil
	}
	if isPrintable(r, length) {
		setString(p, "timezone", javaUTF8(r.Read(length)))
		return nil
	}
	for r.Err() == nil && r.Offset() < endIndex {
		extendedLength := int(r.U16())
		extendedEndIndex := r.Offset() + extendedLength
		extendedType := r.U16()
		switch extendedType {
		case 0x0001:
			p.Set("fuel1", float64(r.U16())/10.0)
			r.U8() // unused
		case 0x0023:
			v, err := parseDouble(latin1(r.Read(6)))
			if err != nil {
				return err
			}
			p.Set("fuel2", v)
		case 0x002D:
			if extendedLength == 6 {
				p.Set(protocol.KeyPower, float64(r.U32())/1000.0)
			} else {
				p.Set(protocol.KeyBattery, float64(r.U16())/1000.0)
			}
		case 0x0089:
			alarm := uint64(r.U32())
			if !check(alarm, 0) {
				p.AddAlarm(protocol.AlarmPowerOff)
			}
			if !check(alarm, 12) {
				p.AddAlarm(protocol.AlarmRemoving)
			}
		case 0x00B2:
			setString(p, protocol.KeyICCID, stripTrailing('f', hexDump(r.Read(10))))
		case 0x00B9:
			r.U8() // count
			n := extendedLength - 3
			if n < 0 {
				return errMalformed
			}
			values := javaSplit(latin1(r.Read(n)), ",")
			for i := 0; i < len(values)/2; i++ {
				rssi, err := parseInt(values[i*2+1])
				if err != nil {
					return err
				}
				network.WifiPoints = append(network.WifiPoints, wifi(values[i*2], rssi))
			}
		case 0x00C5:
			alarm := uint64(r.U32())
			if !check(alarm, 6) {
				p.AddAlarm(protocol.AlarmVibration)
			}
			switch binary.Between(alarm, 23, 25) {
			case 0:
				p.Set(protocol.KeyMotion, true)
			case 1:
				p.Set(protocol.KeyMotion, false)
			}
		case 0x00C6:
			batteryAlarm := int(r.U8())
			if batteryAlarm == 0x03 || batteryAlarm == 0x04 {
				p.Set(protocol.KeyAlarm, protocol.AlarmLowBattery)
			}
			p.Set("batteryAlarm", batteryAlarm)
		case 0x00CE:
			p.Set(protocol.KeyPower, float64(r.U16())/100.0)
		case 0x00D8:
			mcc := int(r.U16())
			mnc := int(r.U8())
			lac := int64(r.U16())
			cid := int64(r.U32())
			network.CellTowers = append(network.CellTowers, cell(mcc, mnc, lac, cid, 0))
		case 0x00A8, 0x00E1:
			p.Set(protocol.KeyBatteryLevel, int(r.U8()))
		}
		r.Seek(extendedEndIndex)
	}
	return nil
}

func (d *decoder) decodeF3(p *protocol.Position, r *binary.Reader, endIndex int, isAovx bool) {
	if isAovx {
		mask := uint64(r.U8())
		index := 0
		for r.Err() == nil && r.Offset() < endIndex {
			index++
			tag := "tag" + strconv.Itoa(index)
			setString(p, tag+"Mac", hexDump(r.Read(6)))
			p.Set(tag+"Rssi", int(r.I8()))
			if check(mask, 0) {
				setString(p, tag+"Name", javaTrim(latin1(r.Read(10))))
			}
			if check(mask, 1) {
				r.Skip(2) // firmware version
			}
			if check(mask, 2) {
				p.Set(tag+"Battery", float64(r.U16())/1000.0)
			}
			if check(mask, 3) {
				p.Set(tag+"Temp", float64(r.I16())/10.0)
			}
			if check(mask, 4) {
				p.Set(tag+"Humidity", float64(r.I16())/10.0)
			}
			if check(mask, 5) {
				r.Skip(6) // accelerometer
			}
			if check(mask, 6) {
				r.Skip(2) // reserved
			}
			if check(mask, 7) {
				r.Skip(2) // reserved
			}
		}
		return
	}
	for r.Err() == nil && r.Offset() < endIndex {
		extendedType := r.U16()
		extendedLength := int(r.U8())
		switch extendedType {
		case 0x0002:
			p.Set(protocol.KeyOBDSpeed, float64(r.U16())/10.0)
		case 0x0003:
			p.Set(protocol.KeyRPM, int(r.U16()))
		case 0x0004:
			p.Set(protocol.KeyPower, float64(r.U16())/1000.0)
		case 0x0005:
			p.Set(protocol.KeyOBDOdometer, int64(r.U32())*100)
		case 0x0007:
			p.Set(protocol.KeyFuelConsumption, float64(r.U16())/10.0)
		case 0x0008:
			p.Set(protocol.KeyEngineLoad, float64(r.U16())/10.0)
		case 0x0009:
			p.Set(protocol.KeyCoolantTemp, int(r.U16())-40)
		case 0x000B:
			p.Set("intakePressure", int(r.U16()))
		case 0x000C:
			p.Set("intakeTemp", int(r.U16())-40)
		case 0x000D:
			p.Set("intakeFlow", int(r.U16()))
		case 0x000E:
			p.Set(protocol.KeyThrottle, int(r.U16())*100/255)
		case 0x0050:
			setString(p, protocol.KeyVIN, latin1(r.Read(17)))
		case 0x0051:
			if extendedLength > 0 {
				setString(p, "cvn", hexDump(r.Read(extendedLength)))
			}
		case 0x0052:
			if extendedLength > 0 {
				setString(p, "calid", latin1(r.Read(extendedLength)))
			}
		case 0x0100:
			p.Set(protocol.KeyOdometerTrip, float64(r.U16())/10.0)
		case 0x0102:
			p.Set("tripFuel", float64(r.U16())/10.0)
		case 0x0112:
			p.Set("hardAccelerationCount", int(r.U16()))
		case 0x0113:
			p.Set("hardDecelerationCount", int(r.U16()))
		case 0x0114:
			p.Set("hardCorneringCount", int(r.U16()))
		default:
			r.Skip(extendedLength)
		}
	}
}

// convertCoordinate ports Jt600ProtocolDecoder.convertCoordinate.
func convertCoordinate(raw int) float64 {
	degrees := raw / 1000000
	minutes := float64(raw%1000000) / 10000.0
	return float64(degrees) + minutes/60
}

func (d *decoder) decodeLocation2(r *binary.Reader, typ int) (*protocol.Position, error) {
	p := d.newPosition()

	// Jt600ProtocolDecoder.decodeBinaryLocation
	day, month, year := bcd(r, 2), bcd(r, 2), bcd(r, 2)
	hour, minute, second := bcd(r, 2), bcd(r, 2), bcd(r, 2)
	setTime(p, dateBuilder(time.UTC, year, month, day, hour, minute, second))
	latitude := convertCoordinate(bcd(r, 8))
	longitude := convertCoordinate(bcd(r, 9))
	flags := uint64(uint8(r.I8()))
	p.Valid = check(flags, 0)
	if check(flags, 1) {
		p.Latitude = latitude
	} else {
		p.Latitude = -latitude
	}
	if check(flags, 2) {
		p.Longitude = longitude
	} else {
		p.Longitude = -longitude
	}
	p.Speed = protocol.MpsFromKnots(float64(bcd(r, 2)))
	p.Course = float64(r.U8()) * 2.0

	p.Valid = typ != msgLocationReportBlind

	p.Set(protocol.KeyRSSI, int(r.U8()))
	p.Set(protocol.KeySatellites, int(r.U8()))
	p.Set(protocol.KeyOdometer, int64(r.U32())*1000)

	battery := int(r.U8())
	if battery <= 100 {
		p.Set(protocol.KeyBatteryLevel, battery)
	} else if battery == 0xAA || battery == 0xAB {
		p.Set(protocol.KeyCharge, true)
	}

	cid := int64(r.U32())
	lac := int64(r.U16())
	if cid > 0 && lac > 0 {
		mcc, _ := strconv.Atoi(d.s.Option("mcc", "0"))
		mnc, _ := strconv.Atoi(d.s.Option("mnc", "0"))
		p.Network = &protocol.Network{CellTowers: []protocol.CellTower{cell(mcc, mnc, lac, cid, 0)}}
	}

	product := r.U8()
	status := uint64(r.U16())
	alarm := uint64(r.U16())

	if product == 1 || product == 2 {
		if check(alarm, 0) {
			p.AddAlarm(protocol.AlarmLowPower)
		}
	} else if product == 3 {
		p.Set(protocol.KeyBlocked, check(status, 5))
		if check(alarm, 0) {
			p.AddAlarm(protocol.AlarmOverspeed)
		}
		if check(alarm, 1) {
			p.AddAlarm(protocol.AlarmLowPower)
		}
		if check(alarm, 2) {
			p.AddAlarm(protocol.AlarmVibration)
		}
		if check(alarm, 3) {
			p.AddAlarm(protocol.AlarmLowBattery)
		}
		if check(alarm, 5) {
			p.AddAlarm(protocol.AlarmGeofenceEnter)
		}
		if check(alarm, 6) {
			p.AddAlarm(protocol.AlarmGeofenceExit)
		}
	}

	p.Set(protocol.KeyStatus, int(status))

	for r.Err() == nil && r.Remaining() > 2 {
		id := r.U8()
		length := int(r.U8())
		switch id {
		case 0x02:
			p.Altitude = float64(r.I16())
		case 0x10:
			p.Set("wakeSource", int(r.U8()))
		case 0x0A:
			if length == 3 {
				r.U16() // mcc
				r.U8()  // mnc
			} else {
				r.Skip(length)
			}
		case 0x0B:
			decodeLock(p, r, length)
		case 0x0C:
			x := int(r.U16())
			if x > 0x8000 {
				x -= 0x10000
			}
			y := int(r.U16())
			if y > 0x8000 {
				y -= 0x10000
			}
			z := int(r.U16())
			if z > 0x8000 {
				z -= 0x10000
			}
			setString(p, "tilt", fmt.Sprintf("[%d,%d,%d]", x, y, z))
		case 0xFC:
			p.Set(protocol.KeyGeofence, int(r.U8()))
		default:
			r.Skip(length)
		}
	}
	return p, r.Err()
}

func (d *decoder) decodeLocationBatch(r *binary.Reader, typ int) ([]*protocol.Position, error) {
	var positions []*protocol.Position
	locationType := 0
	if typ == msgLocationBatch {
		r.U16() // count
		locationType = int(r.U8())
	}
	for r.Err() == nil && r.Remaining() > 2 {
		var length int
		if typ == msgLocationBatch2 {
			length = int(r.U8())
		} else {
			length = int(r.U16())
		}
		fragment := r.Sub(length)
		if err := r.Err(); err != nil {
			return nil, err
		}
		p, err := d.decodeLocation(fragment)
		if err != nil {
			return nil, err
		}
		if locationType > 0 {
			p.Set(protocol.KeyArchive, true)
		}
		positions = append(positions, p)
	}
	return positions, r.Err()
}
