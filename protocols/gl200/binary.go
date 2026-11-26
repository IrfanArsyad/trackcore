package gl200

// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.protocol.Gl200BinaryProtocolDecoder@45ae7321. Reads throw on
// underflow like Netty ByteBuf (see java.go); attribute value types follow
// the Java boxing (Integer -> int, Long -> int64, Double -> float64).

import (
	"encoding/hex"
	"fmt"
	"time"

	"trackcore/internal/protocol"
)

const (
	msgRspLCB        = 3
	msgRspGeo        = 8
	msgRspCompressed = 100

	msgEvtBPL = 6
	msgEvtVGN = 45
	msgEvtVGF = 46
	msgEvtUPD = 15
	msgEvtIDF = 17
	msgEvtGSS = 21
	msgEvtGES = 26
	msgEvtGPJ = 31
	msgEvtRMD = 35
	msgEvtJDS = 33
	msgEvtCRA = 23
	msgEvtUPC = 34

	msgInfGPS = 2
	msgInfCID = 4
	msgInfCSQ = 5
	msgInfVer = 6
	msgInfBat = 7
	msgInfTMZ = 9
	msgInfGIR = 10
)

func decodeBinaryTime(buf *byteBuf) time.Time {
	y := buf.u16()
	mo := buf.u8()
	d := buf.u8()
	h := buf.u8()
	mi := buf.u8()
	s := buf.u8()
	return dateBuilder(y, mo, d, h, mi, s)
}

func readCell(buf *byteBuf) protocol.CellTower {
	mcc := buf.u16()
	mnc := buf.u16()
	lac := buf.u16()
	cid := buf.u16()
	return protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid)}
}

func imeiOf(v int64) string { return fmt.Sprintf("%015d", v) }

func wrap32(v int) int { return int(int32(v)) }

func (d *decoder) decodeBinaryLocation(buf *byteBuf) {
	var positions []*protocol.Position

	typ := buf.u8()
	buf.u32() // mask
	buf.u16() // length
	buf.u8()  // device type
	buf.u16() // protocol version
	buf.u16() // firmware version

	if !d.session(imeiOf(buf.i64())) {
		return
	}

	battery := buf.u8()
	power := buf.u16()

	if typ == msgRspGeo {
		buf.u8() // reserved
		buf.u8() // reserved
	}

	buf.u8() // motion status
	satellites := buf.u8()

	if typ != msgRspCompressed {
		buf.u8() // index
	}

	if typ == msgRspLCB {
		buf.u8() // phone length
		for b := buf.u8(); ; b = buf.u8() {
			if b&0xf == 0xf || b&0xf0 == 0xf0 {
				break
			}
		}
	}

	if typ == msgRspCompressed {
		count := buf.u16()
		var speed, heading, latitude, longitude int
		var tm int64
		for i := 0; i < count; i++ {
			if tm > 0 {
				tm++
			}
			p := d.newPosition()
			switch buf.getU8(buf.readerIndex()) >> (8 - 2) {
			case 1:
				bits := &bitBuffer{buf: &byteBuf{b: buf.slice(3)}}
				bits.readUnsigned(2) // point attribute
				bits.readUnsigned(1) // fix type
				speed = bits.readUnsigned(12)
				heading = bits.readUnsigned(9)
				longitude = buf.i32()
				latitude = buf.i32()
				if tm == 0 {
					tm = buf.u32()
				}
			case 2:
				bits := &bitBuffer{buf: &byteBuf{b: buf.slice(5)}}
				bits.readUnsigned(2) // point attribute
				bits.readUnsigned(1) // fix type
				speed = wrap32(speed + bits.readSigned(7))
				heading = wrap32(heading + bits.readSigned(7))
				longitude = wrap32(longitude + bits.readSigned(12))
				latitude = wrap32(latitude + bits.readSigned(11))
			default:
				buf.u8() // invalid or same
				continue
			}
			p.Valid = true
			setTime(p, time.Unix(tm, 0).UTC())
			speedKph(p, float64(speed)/10.0)
			p.Course = float64(heading)
			p.Longitude = float64(longitude) / 1000000.0
			p.Latitude = float64(latitude) / 1000000.0
			positions = append(positions, p)
		}
	} else {
		count := buf.u8()
		for i := 0; i < count; i++ {
			p := d.newPosition()
			p.Set(protocol.KeyBatteryLevel, battery)
			p.Set(protocol.KeyPower, power)
			p.Set(protocol.KeySatellites, satellites)

			hdop := buf.u8()
			p.Valid = hdop > 0
			p.Set(protocol.KeyHDOP, hdop)

			speedKph(p, float64(buf.u24())/10.0)
			p.Course = float64(buf.u16())
			p.Altitude = float64(buf.i16())
			p.Longitude = float64(buf.i32()) / 1000000.0
			p.Latitude = float64(buf.i32()) / 1000000.0
			setTime(p, decodeBinaryTime(buf))
			addCell(p, readCell(buf))
			buf.u8() // reserved
			positions = append(positions, p)
		}
	}
	d.add(positions...)
}

func (d *decoder) decodeBinaryEvent(buf *byteBuf) {
	p := &protocol.Position{Attributes: map[string]any{}}

	typ := buf.u8()
	buf.u32() // mask
	buf.u16() // length
	buf.u8()  // device type
	buf.u16() // protocol version

	p.Set(protocol.KeyVersionFw, fmt.Sprint(buf.u16()))

	if !d.session(imeiOf(buf.i64())) {
		return
	}
	p.UniqueID = d.uniqueID

	p.Set(protocol.KeyBatteryLevel, buf.u8())
	p.Set(protocol.KeyPower, buf.u16())
	buf.u8() // motion status
	p.Set(protocol.KeySatellites, buf.u8())

	switch typ {
	case msgEvtBPL:
		buf.u16() // backup battery voltage
	case msgEvtVGN, msgEvtVGF:
		buf.u16() // reserved
		buf.u8()  // report type
		buf.u32() // ignition duration
	case msgEvtUPD:
		buf.u16() // code
		buf.u8()  // retry
	case msgEvtIDF:
		buf.u32() // idling duration
	case msgEvtGSS:
		buf.u8()  // gps signal status
		buf.u32() // reserved
	case msgEvtGES:
		buf.u16() // trigger geo id
		buf.u8()  // trigger geo enable
		buf.u8()  // trigger mode
		buf.u32() // radius
		buf.u32() // check interval
	case msgEvtGPJ:
		buf.u8() // cw jamming value
		buf.u8() // gps jamming state
	case msgEvtRMD:
		buf.u8() // roaming state
	case msgEvtJDS:
		buf.u8() // jamming state
	case msgEvtCRA:
		buf.u8() // crash counter
	case msgEvtUPC:
		buf.u8()  // command id
		buf.u16() // result
	}

	buf.u8() // count

	hdop := buf.u8()
	p.Valid = hdop > 0
	p.Set(protocol.KeyHDOP, hdop)

	speedKph(p, float64(buf.u24())/10.0)
	p.Course = float64(buf.u16())
	p.Altitude = float64(buf.i16())
	p.Longitude = float64(buf.i32()) / 1000000.0
	p.Latitude = float64(buf.i32()) / 1000000.0
	setTime(p, decodeBinaryTime(buf))
	addCell(p, readCell(buf))
	buf.u8() // reserved

	d.add(p)
}

func (d *decoder) decodeBinaryInformation(buf *byteBuf) {
	p := &protocol.Position{Attributes: map[string]any{}}

	typ := buf.u8()
	buf.u32() // mask
	buf.u16() // length

	if !d.session(imeiOf(buf.i64())) {
		return
	}
	p.UniqueID = d.uniqueID

	buf.u8()  // device type
	buf.u16() // protocol version

	p.Set(protocol.KeyVersionFw, fmt.Sprint(buf.u16()))

	if typ == msgInfVer {
		buf.u16() // hardware version
		buf.u16() // mcu version
		buf.u16() // reserved
	}

	buf.u8() // motion status
	buf.u8() // reserved

	p.Set(protocol.KeySatellites, buf.u8())

	buf.u8()    // mode
	buf.skip(7) // last fix time
	buf.u8()    // reserved
	buf.u8()
	buf.u16() // response report mask
	buf.u16() // ign interval
	buf.u16() // igf interval
	buf.u32() // reserved
	buf.u8()  // reserved

	if typ == msgInfBat {
		p.Set(protocol.KeyCharge, buf.u8() != 0)
		p.Set(protocol.KeyPower, float64(buf.u16())/1000.0)
		p.Set(protocol.KeyBattery, float64(buf.u16())/1000.0)
		p.Set(protocol.KeyBatteryLevel, buf.u8())
	}

	buf.skip(10) // iccid

	if typ == msgInfCSQ {
		p.Set(protocol.KeyRSSI, buf.u8())
		buf.u8()
	}

	buf.u8()  // time zone flags
	buf.u16() // time zone offset

	if typ == msgInfGIR {
		buf.u8() // gir trigger
		buf.u8() // cell number
		addCell(p, readCell(buf))
		buf.u8() // ta
		buf.u8() // rx level
	}

	t := decodeBinaryTime(buf)
	getLastLocation(p, &t)

	d.add(p)
}

// readVariableLength is Gl200BinaryProtocolDecoder.readVariableLength.
func readVariableLength(buf *byteBuf) int {
	v := buf.u8()
	if v&0x80 != 0 {
		v = (v&0x7f)<<8 | buf.u8()
	}
	return v
}

func (d *decoder) decodeBinaryFrame(buf *byteBuf) {
	frameStart := buf.readerIndex()

	buf.u8() // header
	buf.u8() // identifier
	frameLength := buf.u16()

	if buf.u8()&0x80 != 0 { // multi-packet flag
		buf.u16() // frame count and frame number
	}

	imei := hex.EncodeToString(buf.slice(8))[1:]
	if !d.session(imei) {
		return
	}

	buf.u16() // device type
	buf.u16() // protocol version
	buf.u8()  // custom version

	buf.skip(buf.u8()) // reserved field

	var positions []*protocol.Position

	recordsEnd := frameStart + frameLength - 4 // count number, check byte and tail

	for buf.readerIndex() < recordsEnd {
		recordStart := buf.readerIndex()
		recordEnd := recordStart + max(readVariableLength(buf), 9)

		buf.u32() // generated time
		buf.u16() // record count number
		buf.u8()  // record id
		buf.u8()  // event code

		for buf.readerIndex() < recordEnd {
			dataID := readVariableLength(buf)
			dataEnd := readVariableLength(buf) + buf.readerIndex()

			if dataID == 0x52 {
				p := d.newPosition()
				p.Valid = (buf.u8()>>2)&0x3 == 0b10
				p.Longitude = float64(buf.i32()) / 1000000.0
				p.Latitude = float64(buf.i32()) / 1000000.0
				setTime(p, time.Unix(buf.u32(), 0).UTC())
				speedKph(p, float64(buf.u16())/10.0)
				p.Set(protocol.KeyHDOP, float64(buf.u8())/10.0)
				p.Course = float64(buf.u16())
				p.Altitude = float64(buf.u24()) / 10.0
				p.Set(protocol.KeySatellites, buf.u8())
				positions = append(positions, p)
			}

			buf.setReaderIndex(dataEnd)
		}

		buf.setReaderIndex(recordEnd)
	}

	d.add(positions...)
}

// decodeBinaryMessage is Gl200BinaryProtocolDecoder.decode.
func (d *decoder) decodeBinaryMessage(frame []byte) {
	buf := &byteBuf{b: frame}
	if buf.getU8(1) == 0 {
		d.decodeBinaryFrame(buf)
		return
	}
	switch string(buf.slice(4)) {
	case "+RSP":
		d.decodeBinaryLocation(buf)
	case "+INF":
		d.decodeBinaryInformation(buf)
	case "+EVT":
		d.decodeBinaryEvent(buf)
	}
}
