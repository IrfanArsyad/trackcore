// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt808ProtocolDecoder@45ae7321
// (decodeTransparent: 0x0900 uplink pass-through payloads).

package jt808

import (
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
	"trackcore/internal/protocol/binary"
)

func (d *decoder) decodeTransparent(r *binary.Reader) (*protocol.Position, error) {
	typ := r.U8()
	switch typ {
	case 0x40:
		p := d.newPosition()
		getLastLocation(p, nil)
		data := javaTrim(latin1(r.Read(r.Remaining())))
		if strings.HasPrefix(data, "GTSL") {
			values := javaSplit(data, "|")
			if len(values) > 4 {
				setString(p, protocol.KeyDriverUniqueID, values[4])
			}
		} else {
			setString(p, "data", data)
		}
		if len(p.Attributes) == 0 {
			return nil, nil
		}
		return p, nil

	case 0x41:
		p := d.newPosition()
		getLastLocation(p, nil)
		n := r.Remaining() - 2
		if n < 0 {
			return nil, errMalformed
		}
		if err := decodeObdRt(p, javaTrim(latin1(r.Read(n)))); err != nil {
			return nil, err
		}
		return p, nil

	case 0xF0:
		p := d.newPosition()
		if strings.HasPrefix(d.model, "JC") {
			getLastLocation(p, nil)
			n := r.Remaining() - 2
			if n < 0 {
				return nil, errMalformed
			}
			setString(p, protocol.KeyResult, latin1(r.Read(n)))
			return p, nil
		}

		t := readDate(r, d.loc)
		if r.U8() > 0 {
			p.Set(protocol.KeyArchive, true)
		}
		r.U8() // vehicle type

		subtype := r.U8()
		switch subtype {
		case 0x01:
			count := int(r.U8())
			for i := 0; i < count && r.Err() == nil; i++ {
				id := int(r.U16())
				length := int(r.U8())
				decodeTransparentValue(p, r, id, length)
			}
			getLastLocation(p, &t)
			d.decodeCoordinates(p, r)
			setTime(p, t)
		case 0x02:
			var codes []string
			count := int(r.U16())
			for i := 0; i < count && r.Err() == nil; i++ {
				r.U32() // system id
				codeCount := int(r.U16())
				for j := 0; j < codeCount && r.Err() == nil; j++ {
					r.U32() // dtc
					r.U32() // status
					codes = append(codes, javaTrim(latin1(r.Read(int(r.U16())))))
				}
			}
			setString(p, protocol.KeyDTCs, strings.Join(codes, " "))
			getLastLocation(p, &t)
			d.decodeCoordinates(p, r)
			setTime(p, t)
		case 0x03:
			count := int(r.U8())
			for i := 0; i < count && r.Err() == nil; i++ {
				id := r.U8()
				length := int(r.U8())
				switch id {
				case 0x01:
					p.AddAlarm(protocol.AlarmPowerRestored)
				case 0x02:
					p.AddAlarm(protocol.AlarmPowerCut)
				case 0x0E:
					p.AddAlarm(protocol.AlarmIdle)
				case 0x1A:
					p.AddAlarm(protocol.AlarmAcceleration)
				case 0x1B:
					p.AddAlarm(protocol.AlarmBraking)
				case 0x1C:
					p.AddAlarm(protocol.AlarmCornering)
				case 0x1D, 0x1E, 0x1F:
					p.AddAlarm(protocol.AlarmLaneChange)
				case 0x23:
					p.AddAlarm(protocol.AlarmFatigueDriving)
				case 0x25:
					p.AddAlarm(protocol.AlarmOverspeed)
				case 0x26, 0x27, 0x28:
					p.AddAlarm(protocol.AlarmAccident)
				case 0x31, 0x32:
					p.AddAlarm(protocol.AlarmDoor)
				}
				r.Skip(length)
			}
			getLastLocation(p, &t)
			d.decodeCoordinates(p, r)
			setTime(p, t)
		case 0x04:
			tripProperty := r.U8()
			p.Set("tripNumber", int64(r.U32()))
			r.Skip(6) // start time
			if tripProperty == 0x02 {
				r.Skip(6) // end time
				r.Skip(8) // start location
				r.Skip(8) // end location
				r.Skip(1) // location flags
				p.Set("idlingCount", int(r.U16()))
				p.Set("idlingTime", int(r.U16()))
				p.Set(protocol.KeyOdometerTrip, int64(r.U16())*100)
				p.Set("tripFuel", float64(r.U16())/100.0)
			}
			getLastLocation(p, &t)
		case 0x0B:
			if r.U8() > 0 {
				setString(p, protocol.KeyVIN, latin1(r.Read(17)))
			}
			getLastLocation(p, &t)
		case 0x15:
			event := int(r.I32())
			switch event {
			case 51:
				p.AddAlarm(protocol.AlarmAcceleration)
			case 52:
				p.AddAlarm(protocol.AlarmBraking)
			case 53:
				p.AddAlarm(protocol.AlarmCornering)
			case 54:
				p.AddAlarm(protocol.AlarmLaneChange)
			case 56:
				p.AddAlarm(protocol.AlarmAccident)
			default:
				p.Set(protocol.KeyEvent, event)
			}
			getLastLocation(p, &t)
		default:
			return nil, nil
		}
		return p, nil

	case 0xFF:
		p := d.newPosition()
		p.Valid = true
		setTime(p, readDate(r, d.loc))
		p.Latitude = float64(r.I32()) / 1000000.0
		p.Longitude = float64(r.I32()) / 1000000.0
		p.Altitude = float64(r.I16())
		p.Speed = protocol.MpsFromKph(float64(r.U16()) / 10.0)
		p.Course = float64(r.U16())
		return p, nil

	case 0xF3:
		p := d.newPosition()
		var deviceTime *time.Time
		for r.Err() == nil && r.Remaining() > 4 {
			subtype := r.U16()
			length := int(r.U16())
			endIndex := r.Offset() + length
			switch subtype {
			case 0x0002:
				p.Set("collision", float64(r.U16())/256.0/100.0)
			case 0x0006:
				t := readDate(r, d.loc)
				p.DeviceTime = t
				deviceTime = &t
			}
			r.Seek(endIndex)
		}
		getLastLocation(p, deviceTime)
		return p, nil

	case 0x53, 0x54:
		p := d.newPosition()
		d.decodeCoordinates(p, r)
		p.Altitude = float64(r.I16())
		p.Speed = protocol.MpsFromKph(float64(r.U16()) / 10.0)
		p.Course = float64(r.U16())
		setTime(p, readDate(r, d.loc))
		if typ == 0x53 {
			r.U8() // total node count across all subcontracted packets
			for r.Err() == nil && r.Remaining() > 2 {
				tag := "tag" + strconv.Itoa(int(r.U8())+1)
				setString(p, tag+"Mac", hexDump(r.Read(6)))
				p.Set(tag+"Rssi", int(r.I8()))
				dataLength := int(r.U8())
				setString(p, tag+"Data", hexDump(r.Read(dataLength)))
			}
		} else {
			for r.Err() == nil && r.Remaining() > 2 {
				mask := uint64(r.U16())
				r.Skip(6) // sample time
				if check(mask, 0) {
					p.Set("lightSensor", int(r.U16()))
				}
				if check(mask, 1) {
					p.Set(protocol.KeyDeviceTemp, float64(r.I16())/10.0)
					p.Set(protocol.KeyHumidity, float64(r.I16())/10.0)
				}
				if check(mask, 2) {
					p.Set(protocol.PrefixTemp+"3", float64(r.I16())/10.0)
				}
				if check(mask, 3) {
					r.Skip(6) // acceleration
				}
				if check(mask, 4) {
					p.Set("airPressure", int(r.U16()))
				}
			}
		}
		return p, nil
	}
	return nil, nil
}

func decodeTransparentValue(p *protocol.Position, r *binary.Reader, id, length int) {
	switch id {
	case 0x0102, 0x0528, 0x0546:
		p.Set(protocol.KeyOdometer, int64(r.U32())*100)
	case 0x0103:
		p.Set(protocol.KeyFuel, float64(r.U32())/100.0)
	case 0x0111:
		p.Set("fuelTemp", int(r.U8())-40)
	case 0x012E:
		p.Set("oilLevel", float64(r.U16())/10.0)
	case 0x052A:
		p.Set(protocol.KeyFuel, float64(r.U16())/100.0)
	case 0x0105, 0x052C:
		p.Set(protocol.KeyFuelUsed, float64(r.U32())/100.0)
	case 0x014A, 0x0537, 0x0538, 0x0539:
		p.Set(protocol.KeyFuelConsumption, float64(r.U16())/100.0)
	case 0x052B:
		p.Set(protocol.KeyFuel, int(r.U8()))
	case 0x052D:
		p.Set(protocol.KeyCoolantTemp, int(r.U8())-40)
	case 0x052E:
		p.Set("airTemp", int(r.U8())-40)
	case 0x0530:
		p.Set(protocol.KeyPower, float64(r.U16())/1000.0)
	case 0x0535:
		p.Set(protocol.KeyOBDSpeed, float64(r.U16())/10.0)
	case 0x0536:
		p.Set(protocol.KeyRPM, int(r.U16()))
	case 0x053D:
		p.Set("intakePressure", float64(r.U16())/10.0)
	case 0x0544:
		p.Set("liquidLevel", int(r.U8()))
	case 0x0547, 0x0548:
		p.Set(protocol.KeyThrottle, int(r.U8()))
	case 0xFEEC:
		setString(p, protocol.KeyVIN, latin1(r.Read(length)))
	default:
		key := protocol.PrefixIO + strconv.Itoa(id)
		switch length {
		case 1:
			p.Set(key, int(r.U8()))
		case 2:
			p.Set(key, int(r.U16()))
		case 4:
			p.Set(key, int64(r.U32()))
		default:
			r.Skip(length)
		}
	}
}
