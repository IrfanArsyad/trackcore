package gl200

// Ported from Traccar v6.17.0 (Apache-2.0)
// org.traccar.protocol.Gl200TextProtocolDecoder@45ae7321. Method and branch
// order follow upstream so the port can be diffed line by line. Field
// indexing uses Go slices; an out-of-range index or malformed number panics
// and is recovered by Adapter.Decode exactly where Java would throw.
// Attribute value types follow Java boxing (Integer -> int, Long -> int64,
// Double -> float64, Boolean -> bool).

import (
	"encoding/hex"
	"math/bits"
	"regexp"
	"strconv"
	"strings"
	"time"

	"trackcore/internal/protocol"
)

var protocolModels = map[string]string{
	"02": "GL200", "04": "GV200", "06": "GV300", "07": "GT500", "08": "GMT100", "09": "GV50P",
	"0F": "GV55", "10": "GV55 LITE", "11": "GL500", "12": "ATPLUS", "1A": "GL300", "1F": "GV500",
	"21": "GL200", "25": "GV300", "27": "GV300W", "28": "GL300VC", "2C": "GL300W", "2D": "GV500VC",
	"2E": "GL53MG", "2F": "GV55", "4F": "GV56", "30": "GL300", "31": "GV65", "35": "GV200",
	"36": "GV500", "3F": "GMT100", "40": "GL500", "41": "GV75W", "42": "GT501", "44": "GL530",
	"45": "GB100", "50": "GV55W", "52": "GL50", "55": "GL50B", "5E": "GV500MAP", "6E": "GV310LAU",
	"74": "GV350CEU", "BD": "CV200", "C2": "GV600M", "C3": "GL320M", "DC": "GV600MG", "DE": "GL500M",
	"DF": "CV100LG", "F1": "GV350M", "F8": "GV800W", "FC": "GV600W", "FE": "GV50M",
	"802004": "GV58LAU", "802005": "GV355CEU", "80201E": "GV30CEU",
}

// matches is String.matches(regex) (full match).
func matches(s string, re *regexp.Regexp) bool { return re.MatchString(s) }

func full(expr string) *regexp.Regexp { return regexp.MustCompile(`\A(?:` + expr + `)\z`) }

var (
	reModelGL5Group   = full(`GL5.*|GT500MA|GT501|ATWG7|ATPLUS`)
	reModelNoOdometer = full(`GL320M|GT500MA|GT501|ATWG7|ATPLUS`)
	reModelGV35xCEU   = full(`GV35.CEU`)
	reModelFriBasic   = full(`GL200|GL300(W|VC)?|GT50[01]|ATWG7|ATPLUS`)
	reModelIgnVirtual = full(`GV500MAP|GV55W|GV350CEU|GV355CEU`)
	reModelGL5x0      = full(`GL5[03]0`)
	reModelIgnZero    = full(`GV50M.*|GV300N?|GV350M|GV600MG|GV350CEU|GV355CEU`)
	reXDigit12        = full(`[0-9a-fA-F]{1,2}`)
	reCoordinate      = full(`-?\d{1,3}\.\d{6}`)
	reDigit4          = full(`\d{4}`)
	reXDigit4         = full(`[0-9a-fA-F]{4}`)
	reXDigit48        = full(`[0-9a-fA-F]{4,8}`)
	reDigit13         = full(`\d{1,3}`)
)

// model is getDeviceModel(deviceSession, protocolVersion).
func (d *decoder) model(protocolVersion string) string {
	if declared := d.s.Model; declared != "" {
		return strings.ToUpper(declared)
	}
	var prefix string
	if len(protocolVersion) > 6 {
		prefix = substring(protocolVersion, 0, 6)
	} else {
		prefix = substring(protocolVersion, 0, 2)
	}
	return protocolModels[prefix]
}

func (d *decoder) initPosition(p *parser) *protocol.Position {
	if p.matches() {
		imei, _ := p.next()
		if d.session(imei) {
			return d.newPosition()
		}
	}
	return nil
}

func (d *decoder) decodeDeviceTime(pos *protocol.Position, p *parser) {
	if p.hasNextN(6) {
		t := p.nextDateTime()
		if d.ignoreFixTime {
			setTime(pos, t)
		} else {
			pos.DeviceTime = t
		}
	}
}

func (d *decoder) sendTime(pos *protocol.Position, t time.Time) {
	if d.ignoreFixTime {
		setTime(pos, t)
	} else {
		pos.DeviceTime = t
	}
}

func decodeAnalog(p *protocol.Position, index int, adc string) {
	if strings.HasPrefix(adc, "F") {
		p.Set("fuel"+itoa(index), parseInt(adc[1:], 10))
	} else {
		p.Set(protocol.PrefixADC+itoa(index), float64(parseInt(adc, 10))/1000.0)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

// parseHours returns milliseconds (Long) or ok=false for null.
func parseHours(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	h := javaSplit(s, ":")
	if len(h) == 0 {
		throw("ArrayIndexOutOfBoundsException")
	}
	v := int64(parseInt(h[0], 10)) * 3600
	if len(h) > 1 {
		v += int64(parseInt(h[1], 10)) * 60
	}
	if len(h) > 2 {
		v += int64(parseInt(h[2], 10))
	}
	return v * 1000, true
}

func setHours(p *protocol.Position, s string) {
	if v, ok := parseHours(s); ok {
		p.Set(protocol.KeyHours, v)
	}
}

func (d *decoder) decodeAck(v []string) *protocol.Position {
	if !d.session(v[2]) {
		return nil
	}
	if v[0] == "+ACK:GTHBD" {
		d.res.Responses = append(d.res.Responses, []byte("+SACK:GTHBD,"+v[1]+","+v[len(v)-1]+"$"))
		d.res.AckPolicy = protocol.AckImmediate
		return nil
	}
	p := d.newPosition()
	t := parseDate(v[len(v)-2])
	getLastLocation(p, &t)
	p.Valid = false
	setString(p, protocol.KeyResult, v[0])
	return p
}

func (d *decoder) decodeInf(v []string) []*protocol.Position {
	index := 1 // header
	protocolVersion := v[index]
	index++
	if len(protocolVersion) > 10 {
		return nil // gt300 protocol
	}
	if !d.session(v[index]) {
		return nil
	}
	index++
	p := d.newPosition()
	model := d.model(protocolVersion)
	index++ // device name

	next := func() string { s := v[index]; index++; return s }

	if s := next(); s != "" {
		switch parseInt(s, 16) {
		case 0x16, 0x1A, 0x12:
			p.Set(protocol.KeyIgnition, false)
			p.Set(protocol.KeyMotion, true)
		case 0x11:
			p.Set(protocol.KeyIgnition, false)
			p.Set(protocol.KeyMotion, false)
		case 0x21:
			p.Set(protocol.KeyIgnition, true)
			p.Set(protocol.KeyMotion, false)
		case 0x22:
			p.Set(protocol.KeyIgnition, true)
			p.Set(protocol.KeyMotion, true)
		case 0x41:
			p.Set(protocol.KeyMotion, false)
		case 0x42:
			p.Set(protocol.KeyMotion, true)
		}
	}

	setString(p, protocol.KeyICCID, next())
	if s := next(); s != "" {
		p.Set(protocol.KeyRSSI, parseInt(s, 10))
	}
	index++ // signal quality
	index++ // external power supply

	if len(v[index+1]) >= 12 {
		index++ // ble sensor mac
		p.Set(protocol.KeyDeviceTemp, parseInt(next(), 10))
		p.Set(protocol.KeyHumidity, parseInt(next(), 10))
	}

	if s := next(); s != "" {
		if strings.Contains(s, ".") {
			p.Set(protocol.KeyOdometer, parseDouble(s)*1000)
		} else {
			p.Set(protocol.KeyPower, float64(parseInt(s, 10))/1000.0)
		}
	}
	if model != "GV500VC" {
		if model == "GV350M" || model == "GV310LAU" {
			index++ // expand mask or network type
		} else if s := next(); s != "" {
			p.Set("power2", float64(parseInt(s, 10))/1000.0)
		}
	}

	if s := next(); s != "" {
		p.Set(protocol.KeyBattery, parseDouble(s))
	}
	if s := next(); s != "" {
		if parseInt(s, 10) == 1 {
			p.Set(protocol.KeyCharge, true)
		}
	}

	if model == "GV310LAU" {
		index += 5 // led state, power saving mode, external antenna, last fix time, pin mask
		p.Set(protocol.PrefixADC+"1", parseInt(next(), 10))
		p.Set(protocol.PrefixADC+"2", parseInt(next(), 10))
		p.Set(protocol.PrefixADC+"3", parseInt(next(), 10))
	}

	t := parseDate(v[len(v)-2])
	d.sendTime(p, t)
	dt := p.DeviceTime
	getLastLocation(p, &dt)
	return []*protocol.Position{p}
}

var patternVer = newPattern().
	text("+").expression("(?:RESP|BUFF):GTVER,").
	expression("(?:.{6}|.{10})?,"). // protocol version
	number("(d{15}|x{14}),").       // imei
	expression("[^,]*,").           // device name
	expression("([^,]*),").         // device type
	number("(xxxx),").              // firmware version
	number("(xxxx),").              // hardware version
	number("(dddd)(dd)(dd)").       // date (yyyymmdd)
	number("(dd)(dd)(dd),").        // time (hhmmss)
	number("(xxxx)").               // counter
	text("$").optional().
	compile()

func (d *decoder) decodeVer(sentence string) []*protocol.Position {
	pr := newParser(patternVer, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	if s, _ := pr.next(); s != "" {
		setString(p, "deviceType", s)
	}
	if v, ok := pr.nextHexInt(); ok {
		p.Set(protocol.KeyVersionFw, v)
	}
	if v, ok := pr.nextHexInt(); ok {
		p.Set(protocol.KeyVersionHw, v)
	}
	t := pr.nextDateTime()
	getLastLocation(p, &t)
	return []*protocol.Position{p}
}

var patternLocation = newPattern().
	number("(d{1,2}.?d?)?,").            // hdop
	number("(d{1,3}.d)?,").              // speed
	number("(d{1,3}.?d?)?,").            // course
	number("(-?d{1,5}.d)?,").            // altitude
	number("(-?d{1,3}.d{6})?,").         // longitude
	number("(-?d{1,2}.d{6})?,").         // latitude
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	groupBegin().
	number(",d+").                  // wifi count
	number("((?:,x{12},-d+,,,)+)"). // wifi
	groupEnd("?").
	text(",").
	number("(d+)?,"). // mcc
	number("(d+)?,"). // mnc
	groupBegin().
	number("(d+),"). // lac
	number("(d+),"). // cid
	or().
	number("(x+)?,"). // lac
	number("(x+)?,"). // cid
	groupEnd("").
	number("(?:d+|(d+.d))?,"). // rssi / odometer
	String()

// decodeLocationParser is decodeLocation(Position, Parser).
func decodeLocationParser(p *protocol.Position, pr *parser) {
	hdop, hasHdop := pr.nextDouble()
	p.Valid = !hasHdop || hdop > 0
	if hasHdop {
		p.Set(protocol.KeyHDOP, hdop)
	}

	speedKph(p, pr.nextDoubleDef(0))
	p.Course = pr.nextDoubleDef(0)
	p.Altitude = pr.nextDoubleDef(0)

	if pr.hasNextN(8) {
		p.Valid = true
		p.Longitude, _ = pr.nextDouble()
		p.Latitude, _ = pr.nextDouble()
		setTime(p, pr.nextDateTime())
	} else {
		getLastLocation(p, nil)
	}

	var network protocol.Network

	if pr.hasNext() {
		values := javaSplit(pr.nextString(), ",")
		for i := 0; i < len(values); i += 5 {
			mac := formatMac(values[i+1])
			network.WifiPoints = append(network.WifiPoints,
				protocol.WifiAccessPoint{MAC: mac, Signal: parseInt(values[i+2], 10)})
		}
	}

	if pr.hasNextN(6) {
		mcc, _ := pr.nextInt()
		mnc, _ := pr.nextInt()
		if pr.hasNextN(2) {
			lac, _ := pr.nextInt()
			cid, _ := pr.nextInt()
			network.CellTowers = append(network.CellTowers,
				protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid)})
		}
		if pr.hasNextN(2) {
			lac, _ := pr.nextHexInt()
			cid, _ := pr.nextHexInt()
			network.CellTowers = append(network.CellTowers,
				protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: int64(cid)})
		}
	}

	if network.WifiPoints != nil || network.CellTowers != nil {
		n := network
		p.Network = &n
	}

	if pr.hasNext() {
		v, _ := pr.nextDouble()
		p.Set(protocol.KeyOdometer, v*1000)
	}
}

// decodeLocationValues is decodeLocation(Position, String model, String[] v, int index).
func decodeLocationValues(p *protocol.Position, model string, v []string, index int) int {
	next := func() string { s := v[index]; index++; return s }

	if s := next(); s != "" {
		p.Set(protocol.KeyHDOP, parseDouble(s))
	}
	if s := next(); s != "" {
		speedKph(p, parseDouble(s))
	} else {
		speedKph(p, 0)
	}
	if s := next(); s != "" {
		p.Course = parseDouble(s)
	} else {
		p.Course = 0
	}
	if s := next(); s != "" {
		p.Altitude = parseDouble(s)
	} else {
		p.Altitude = 0
	}

	if v[index] != "" && v[index+1] != "" && v[index+2] != "" {
		p.Valid = true
		p.Longitude = parseDouble(next())
		p.Latitude = parseDouble(next())
		setTime(p, parseDate(next()))
	} else {
		index += 3
		getLastLocation(p, nil)
	}

	var network protocol.Network

	if len(v[index+1]) == 12 {
		count := parseInt(next(), 10)
		for i := 0; i < count; i++ {
			mac := formatMac(next())
			network.WifiPoints = append(network.WifiPoints,
				protocol.WifiAccessPoint{MAC: mac, Signal: parseInt(next(), 10)})
			index += 3 // reserved
		}
	}

	if v[index] != "" {
		mcc := parseInt(next(), 10)
		mnc := parseInt(next(), 10)
		lac := parseInt(next(), 16)
		cid := parseLong(next(), 16)
		network.CellTowers = append(network.CellTowers,
			protocol.CellTower{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: cid})
	} else {
		index += 4
	}

	if model == "GT500" {
		if v[index] != "" {
			mac := formatMac(v[index])
			network.WifiPoints = append(network.WifiPoints,
				protocol.WifiAccessPoint{MAC: mac, Signal: parseInt(v[index+1], 10)})
		}
		index += 2 // mac and rssi
	}

	if network.WifiPoints != nil || network.CellTowers != nil {
		n := network
		p.Network = &n
	}

	if matches(model, reModelGL5Group) {
		if s := next(); s != "" && model != "ATPLUS" {
			p.Set(protocol.KeyRSSI, parseInt(s, 10))
		}
		if strings.HasPrefix(model, "GL5") {
			index++ // csq ber
		}
	}

	if model == "GL53MG" {
		if s := next(); s != "" {
			p.Set(protocol.KeySatellites, parseInt(s, 10))
		}
	} else if !matches(model, reModelNoOdometer) {
		if value := next(); value != "" {
			if strings.Contains(value, ".") {
				p.Set(protocol.KeyOdometer, parseDouble(value)*1000)
			} else {
				appendMask := int64(parseInt(value, 16))
				if check(appendMask, 0) {
					p.Set(protocol.KeySatellites, parseInt(next(), 10))
				}
				if check(appendMask, 1) {
					index++ // trigger type
				}
				if check(appendMask, 4) {
					index++ // gnss jamming state
				}
			}
		}
	}

	return index
}

var patternObd = newPattern().
	text("+RESP:GTOBD,").
	expression("(?:.{6}|.{10})?,").   // protocol version
	number("(d{15}|x{14}),").         // imei
	expression("(?:[0-9A-Z]{17})?,"). // vin
	expression("[^,]{0,20},").        // device name
	expression("[01],").              // report type
	number("x{1,8},").                // report mask
	expression("(?:[0-9A-Z]{17})?,"). // vin
	number("[01],").                  // obd connect
	number("(?:d{1,5})?,").           // obd voltage
	number("(?:x{8})?,").             // support pids
	number("(d{1,5})?,").             // engine rpm
	number("(d{1,3})?,").             // speed
	number("(-?d{1,3})?,").           // coolant temp
	number("(d+.?d*|Inf|NaN)?,").     // fuel consumption
	number("(d{1,5})?,").             // dtcs cleared distance
	number("(?:d{1,5})?,").
	expression("([01])?,").     // obd connect
	number("(d{1,3})?,").       // number of dtcs
	number("(x*),").            // dtcs
	number("(d{1,3})?,").       // throttle
	number("(?:d{1,3})?,").     // engine load
	number("(d{1,3})?,").       // fuel level
	expression("(?:[0-9A],)?"). // obd protocol
	number("(d+),").            // odometer
	expression(patternLocation).
	number("(d{1,7}.d)?,").              // odometer
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func setInt(p *protocol.Position, key string, v int, ok bool) {
	if ok {
		p.Set(key, v)
	}
}

func (d *decoder) decodeObd(sentence string) []*protocol.Position {
	pr := newParser(patternObd, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}

	v, ok := pr.nextInt()
	setInt(p, protocol.KeyRPM, v, ok)
	v, ok = pr.nextInt()
	setInt(p, protocol.KeyOBDSpeed, v, ok)
	v, ok = pr.nextInt()
	setInt(p, protocol.PrefixTemp+"1", v, ok)
	if s, _ := pr.next(); s != "" {
		setString(p, protocol.KeyFuelConsumption, s)
	}
	v, ok = pr.nextInt()
	setInt(p, "dtcsClearedDistance", v, ok)
	if pr.hasNext() {
		v, _ = pr.nextInt()
		p.Set("odbConnect", v == 1)
	}
	v, ok = pr.nextInt()
	setInt(p, "dtcsNumber", v, ok)
	if s, _ := pr.next(); s != "" {
		setString(p, "dtcsCodes", s)
	}
	v, ok = pr.nextInt()
	setInt(p, protocol.KeyThrottle, v, ok)
	v, ok = pr.nextInt()
	setInt(p, protocol.KeyFuel, v, ok)
	if pr.hasNext() {
		v, _ = pr.nextInt()
		p.Set(protocol.KeyOBDOdometer, int(int32(v)*1000))
	}

	decodeLocationParser(p, pr)

	if pr.hasNext() {
		f, _ := pr.nextDouble()
		p.Set(protocol.KeyOBDOdometer, d2i(f*1000))
	}

	d.decodeDeviceTime(p, pr)

	return []*protocol.Position{p}
}

func (d *decoder) decodeCan(v []string) []*protocol.Position {
	index := 1 // header
	protocolVersion := v[index]
	index++
	if !d.session(v[index]) {
		return nil
	}
	index++

	p := d.newPosition()
	model := d.model(protocolVersion)
	index++ // device name
	index++ // report type
	index++ // can bus state
	next := func() string { s := v[index]; index++; return s }
	reportMask := parseLong(next(), 16)

	if check(reportMask, 0) {
		setString(p, protocol.KeyVIN, next())
	}
	if check(reportMask, 1) {
		if s := next(); s != "" {
			p.Set(protocol.KeyIgnition, parseInt(s, 10) > 0)
		}
	}
	if check(reportMask, 2) {
		if s := next(); s != "" && strings.HasPrefix(s, "H") {
			p.Set(protocol.KeyOBDOdometer, parseLong(s[1:], 10)*100)
		}
	}
	if check(reportMask, 3) {
		if s := next(); s != "" && !strings.HasPrefix(s, "K") {
			p.Set(protocol.KeyFuelUsed, parseDouble(strings.TrimPrefix(s, "L")))
		}
	}
	if check(reportMask, 5) {
		if s := next(); s != "" {
			p.Set(protocol.KeyRPM, parseInt(s, 10))
		}
	}
	if check(reportMask, 4) {
		if s := next(); s != "" {
			p.Set(protocol.KeyOBDSpeed, parseInt(s, 10))
		}
	}
	if check(reportMask, 6) {
		if s := next(); s != "" {
			p.Set(protocol.KeyCoolantTemp, parseInt(s, 10))
		}
	}
	if check(reportMask, 7) {
		if s := next(); s != "" && strings.HasPrefix(s, "L/H") {
			p.Set(protocol.KeyFuelConsumption, parseDouble(s[3:]))
		}
	}
	if check(reportMask, 8) {
		if s := next(); s != "" {
			p.Set(protocol.KeyFuel, parseDouble(s[1:]))
		}
	}
	if check(reportMask, 9) {
		if s := next(); s != "" {
			p.Set("range", parseLong(s, 10)*100)
		}
	}
	if check(reportMask, 10) {
		if s := next(); s != "" {
			p.Set(protocol.KeyThrottle, parseInt(s, 10))
		}
	}
	if check(reportMask, 11) {
		if s := next(); s != "" {
			p.Set(protocol.KeyHours, msFromHours(parseDouble(s)))
		}
	}
	if check(reportMask, 12) {
		if s := next(); s != "" {
			p.Set(protocol.KeyDrivingTime, parseDouble(s))
		}
	}
	if check(reportMask, 13) {
		if s := next(); s != "" {
			p.Set("idleHours", parseDouble(s))
		}
	}
	if check(reportMask, 14) {
		if s := next(); s != "" && !strings.HasPrefix(s, "K") {
			p.Set("idleFuelConsumption", parseDouble(strings.TrimPrefix(s, "L")))
		}
	}
	if check(reportMask, 15) {
		if s := next(); s != "" {
			p.Set(protocol.KeyAxleWeight, parseInt(s, 10))
		}
	}
	if check(reportMask, 16) {
		if s := next(); s != "" {
			p.Set("tachographInfo", parseInt(s, 16))
		}
	}
	if check(reportMask, 17) {
		if s := next(); s != "" {
			p.Set("indicators", parseInt(s, 16))
		}
	}
	if check(reportMask, 18) {
		if s := next(); s != "" {
			p.Set("lights", parseInt(s, 16))
		}
	}
	if check(reportMask, 19) {
		if s := next(); s != "" {
			p.Set("doors", parseInt(s, 16))
		}
	}
	if check(reportMask, 20) {
		if s := next(); s != "" {
			p.Set("vehicleOverspeed", parseDouble(s))
		}
	}
	if check(reportMask, 21) {
		if s := next(); s != "" {
			p.Set("engineOverspeed", parseDouble(s))
		}
	}
	if model == "GV350M" {
		for _, bit := range []int{22, 23, 24} { // impulse distance, gross vehicle weight, catalyst liquid level
			if check(reportMask, bit) {
				index++
			}
		}
	} else if matches(model, reModelGV35xCEU) {
		for bit := 23; bit <= 27; bit++ { // engine cold starts .. handbrake applies during ride
			if check(reportMask, bit) {
				index++
			}
		}
	}

	var reportMaskExt int64
	if check(reportMask, 29) {
		if s := next(); s != "" {
			reportMaskExt = parseLong(s, 16)
		}
	}
	if check(reportMaskExt, 0) {
		if s := next(); s != "" {
			if strings.HasPrefix(s, "L") || strings.HasPrefix(s, "P") {
				s = s[1:]
			}
			p.Set("adBlueLevel", parseDouble(s))
		}
	}
	if check(reportMaskExt, 1) {
		if s := next(); s != "" {
			p.Set("axleWeight1", parseInt(s, 10))
		}
	}
	if check(reportMaskExt, 2) {
		if s := next(); s != "" {
			p.Set("axleWeight3", parseInt(s, 10))
		}
	}
	if check(reportMaskExt, 3) {
		if s := next(); s != "" {
			p.Set("axleWeight4", parseInt(s, 10))
		}
	}
	for bit := 4; bit <= 6; bit++ { // tachograph overspeed, motion, direction
		if check(reportMaskExt, bit) {
			index++
		}
	}
	if check(reportMaskExt, 7) {
		if s := next(); s != "" {
			p.Set(protocol.PrefixADC+"1", float64(parseInt(s, 10))/1000.0)
		}
	}
	for bit := 8; bit <= 14; bit++ { // breaking factors .. total brake application
		if check(reportMaskExt, bit) {
			index++
		}
	}
	if check(reportMaskExt, 15) {
		if s := next(); s != "" {
			setString(p, "driver1Card", s)
		}
	}
	if check(reportMaskExt, 16) {
		if s := next(); s != "" {
			setString(p, "driver2Card", s)
		}
	}
	if check(reportMaskExt, 17) {
		if s := next(); s != "" {
			setString(p, "driver1Name", s)
		}
	}
	if check(reportMaskExt, 18) {
		if s := next(); s != "" {
			setString(p, "driver2Name", s)
		}
	}
	if check(reportMaskExt, 19) {
		if s := next(); s != "" {
			setString(p, "registration", s)
		}
	}
	for bit := 20; bit <= 25; bit++ { // expansion information .. ambient temperature
		if check(reportMaskExt, bit) {
			index++
		}
	}
	ceu := matches(model, reModelGV35xCEU)
	if !ceu && check(reportMaskExt, 26) {
		index++ // tachograph driver1 working time mask
	}
	if !ceu && check(reportMaskExt, 27) {
		index++ // tachograph driver2 working time mask
	}
	if check(reportMaskExt, 28) {
		count := 0
		if ceu && v[index] != "" {
			count = parseInt(v[index], 10)
		}
		index += 1 + count // dtc codes
	}
	if check(reportMaskExt, 29) {
		index++ // gaseous fuel level
	}
	if check(reportMaskExt, 30) {
		index++ // tachograph information expand
	}

	var reportMaskCan int64
	if check(reportMaskExt, 31) {
		if s := next(); s != "" {
			reportMaskCan = parseLong(s, 16)
		}
	}
	if check(reportMaskCan, 0) {
		index++ // retarder usage
	}
	if check(reportMaskCan, 1) {
		index++ // power mode
	}
	if model != "GV350CEU" && check(reportMaskCan, 2) {
		index++ // tachograph timestamp
	}
	if ceu {
		for bit := 4; bit <= 12; bit++ {
			if check(reportMaskCan, bit) {
				index++
			}
		}
		if check(reportMaskCan, 14) {
			index++ // gross vehicle weight
		}
		if check(reportMaskCan, 15) {
			count := 0
			if v[index] != "" {
				count = parseInt(v[index], 10)
			}
			index += 1 + count*5 // axle, wheel, pressure, temperature, status
		}
		for bit := 16; bit <= 19; bit++ {
			if check(reportMaskCan, bit) {
				index++
			}
		}
		if check(reportMaskCan, 3) {
			var mask int64
			if v[index] != "" {
				mask = parseLong(v[index], 16)
			}
			index += 1 + bits.OnesCount64(uint64(mask)) // e-genset data
		}
		if check(reportMask, 28) {
			var mask int64
			if v[index] != "" {
				mask = parseLong(v[index], 16)
			}
			index += 1 + bits.OnesCount64(uint64(mask)) // electric vehicle data
		}
	}
	if model == "GV355CEU" {
		for bit := 26; bit <= 27; bit++ {
			if check(reportMaskExt, bit) {
				var mask int64
				if v[index] != "" {
					mask = parseLong(v[index], 16)
				}
				index += 1 + bits.OnesCount64(uint64(mask)) // tachograph working time
			}
		}
	}

	if model != "GV355CEU" && check(reportMask, 30) {
		for v[index] == "" {
			index++
		}
		p.Valid = parseInt(next(), 10) > 0
		if v[index] != "" {
			speedKph(p, parseDouble(next()))
			p.Course = float64(parseInt(next(), 10))
			p.Altitude = parseDouble(next())
			p.Longitude = parseDouble(next())
			p.Latitude = parseDouble(next())
			setTime(p, parseDate(next()))
		} else {
			index += 6 // no location
			getLastLocation(p, nil)
		}
	} else {
		getLastLocation(p, nil)
	}

	if check(reportMask, 31) {
		index += 4 // cell
		index++    // reserved
	}

	index = len(v) - 2
	d.sendTime(p, parseDate(v[index]))

	return []*protocol.Position{p}
}

func decodeStatus(p *protocol.Position, status string) {
	value := parseLong(status, 16)
	ignition := value
	if len(status) != 2 {
		ignition = between(value, 2*8, 3*8)
	}
	if check(ignition, 4) {
		p.Set(protocol.KeyIgnition, false)
	} else if check(ignition, 5) {
		p.Set(protocol.KeyIgnition, true)
	}
	if len(status) > 2 {
		input := between(value, 8, 2*8)
		output := between(value, 0, 8)
		p.Set(protocol.KeyInput, input)
		p.Set(protocol.PrefixIn+"1", check(input, 1))
		p.Set(protocol.PrefixIn+"2", check(input, 2))
		p.Set(protocol.KeyOutput, output)
		p.Set(protocol.PrefixOut+"1", check(output, 0))
		p.Set(protocol.PrefixOut+"2", check(output, 1))
	}
}

// fri result: positions, or nil with fallback=true for the basic decoder.
func (d *decoder) decodeFri(v []string) []*protocol.Position {
	index := 0
	extended := strings.HasSuffix(v[index], "ERI")
	index++
	protocolVersion := v[index]
	index++
	if !d.session(v[index]) {
		return nil
	}
	index++
	next := func() string { s := v[index]; index++; return s }

	model := d.model(protocolVersion)
	vin := ""
	if strings.HasPrefix(model, "GV500") {
		vin = next()
	}
	index++ // device name
	var mask int64
	if extended {
		mask = parseLong(next(), 16)
	}
	if v[index] != "" && !allDigits(v[index]) {
		return nil // non-standard format, handled by basic decoder
	}
	var power float64
	hasPower := false
	if s := next(); s != "" {
		power, hasPower = float64(parseInt(s, 10))/1000.0, true
	}
	reportType, hasReportType := 0, false
	if s := next(); s != "" {
		reportType, hasReportType = parseInt(s, 10), true
	}

	if model == "ATWG7" {
		index++ // motion state
		index++ // wms working mode
	}

	count := parseInt(next(), 10)
	var positions []*protocol.Position
	for i := 0; i < count; i++ {
		p := d.newPosition()
		setString(p, protocol.KeyVIN, vin)
		if model == "GT501" {
			p.Set(protocol.KeySatellites, parseInt(next(), 10))
		}
		index = decodeLocationValues(p, model, v, index)
		positions = append(positions, p)
	}

	if len(positions) == 0 {
		throw("NoSuchElementException")
	}
	p := positions[len(positions)-1]
	if v[len(v)-2] != "" {
		t := parseDate(v[len(v)-2])
		if d.ignoreFixTime {
			setTime(p, t)
			positions = []*protocol.Position{p}
		} else {
			p.DeviceTime = t
		}
	}

	if !extended && matches(model, reModelFriBasic) {
		if model == "ATWG7" && hasReportType {
			p.Set(protocol.KeyMotion, check(int64(reportType), 0))
			p.Set(protocol.KeyCharge, check(int64(reportType), 1))
		}
		if model == "GT501" || model == "ATWG7" {
			index++ // location mode / network
		}
		if value := next(); value != "" {
			if strings.Contains(value, ".") {
				p.Set(protocol.KeyOdometer, parseDouble(value)*1000)
			} else {
				p.Set(protocol.KeyBatteryLevel, parseInt(value, 10))
			}
		}
		return positions
	}

	if hasPower && power > 0 {
		p.Set(protocol.KeyPower, power)
	}

	if !strings.HasPrefix(model, "GL5") {
		if s := next(); s != "" {
			p.Set(protocol.KeyOdometer, parseDouble(s)*1000)
		}
	}
	if index == len(v)-2 {
		return positions
	}
	if !strings.HasPrefix(model, "GL5") && model != "GL320M" {
		setHours(p, next())
		if !strings.HasPrefix(model, "GV50M") {
			if s := next(); s != "" {
				decodeAnalog(p, 1, s)
			}
		}
		if model != "GV350M" && !strings.HasPrefix(model, "GV600M") && !strings.HasPrefix(model, "GV50M") &&
			(!extended || strings.HasPrefix(model, "GV") && !strings.HasPrefix(model, "GV6")) {
			if s := next(); s != "" {
				decodeAnalog(p, 2, s)
			}
		}
	}
	if model == "GV200" || model == "GV310LAU" || model == "GV350CEU" {
		if s := next(); s != "" {
			decodeAnalog(p, 3, s)
		}
	} else if strings.HasPrefix(model, "GV3") && strings.HasSuffix(model, "CEU") ||
		strings.HasPrefix(model, "GV600M") || model == "GV58LAU" {
		index++ // reserved
	}

	switch {
	case strings.HasPrefix(model, "GL5"):
		if s := next(); s != "" {
			p.Set(protocol.KeyBatteryLevel, parseInt(s, 10))
		}
		index++ // mode selection
		if s := next(); s != "" {
			p.Set(protocol.KeyMotion, parseInt(s, 10) > 0)
		}
		if !extended && model == "GL53MG" {
			index += 2 // radio access technology and band
		} else if !extended {
			if s := next(); s != "" {
				p.Set(protocol.PrefixTemp+"1", parseDouble(s))
			}
		}
	case model == "GV200":
		if s := next(); s != "" {
			p.Set(protocol.KeyInput, parseInt(s, 16))
		}
		if s := next(); s != "" {
			p.Set(protocol.KeyOutput, parseInt(s, 16))
		}
		index++ // uart device type
	case model == "GL320M":
		if s := next(); s != "" {
			p.Set(protocol.KeyBatteryLevel, parseInt(s, 10))
		}
		if check(mask, 7) {
			if s := next(); s != "" {
				p.Set("externalBattery", parseInt(s, 10))
			}
		}
	default:
		if s := next(); s != "" {
			p.Set(protocol.KeyBatteryLevel, parseInt(s, 10))
		}
		if s := next(); s != "" {
			decodeStatus(p, s)
		}
		if extended {
			index++ // reserved / uart device type / external power 2
		} else if model != "GV350M" && !strings.HasPrefix(model, "GV600M") && !strings.HasPrefix(model, "GV50M") {
			if s := next(); s != "" {
				p.Set(protocol.KeyRPM, parseInt(s, 10))
			}
			index++ // fuel consumption
			if s := next(); s != "" {
				p.Set(protocol.KeyFuel, parseInt(s, 10))
			}
		}
	}

	if check(mask, 0) && model != "GV350M" {
		if s := next(); s != "" {
			p.Set(protocol.KeyFuel, parseInt(s, 16))
		}
	}

	if check(mask, 29) {
		index += 2 // reserved
		dataMask := int64(parseInt(next(), 16))
		if check(dataMask, 0) {
			if s := next(); s != "" {
				p.Set(protocol.KeyFuel, parseLong(s, 16))
			}
		}
		if check(dataMask, 1) {
			index++ // fuel height
		}
	}

	if check(mask, 1) {
		deviceCount := parseInt(next(), 10)
		for i := 1; i <= deviceCount; i++ {
			index++ // id
			index++ // type
			if s := next(); s != "" {
				p.Set(protocol.PrefixTemp+itoa(i), float64(int16(parseInt(s, 16)))*0.0625)
			}
		}
	}

	if check(mask, 2) {
		return positions // can data not supported
	}

	if (check(mask, 3) || check(mask, 4) || (check(mask, 0) && model == "GV350M")) && index < len(v)-2 {
		deviceCount := parseInt(next(), 10)
		for i := 1; i <= deviceCount; i++ {
			index++ // type
			if model == "GV350M" {
				index++ // uart id
				if check(mask, 0) {
					p.Set(protocol.KeyFuel, parseInt(next(), 16))
				}
			}
			if check(mask, 3) {
				p.Set(protocol.KeyFuel, parseDouble(next()))
			}
			if check(mask, 4) {
				index++ // volume
			}
			if check(mask, 10) {
				index++ // fuel temperature
			}
		}
	}

	if check(mask, 7) && model != "GL320M" {
		deviceCount := parseInt(next(), 10)
		for i := 1; i <= deviceCount; i++ {
			index++ // serial number
			typ := parseInt(next(), 10)
			index++ // temperature
			if typ == 2 {
				index++ // humidity
			}
		}
	}

	if check(mask, 8) && model != "GL320M" {
		deviceCount := parseInt(next(), 10)
		for i := 1; i <= deviceCount; i++ {
			tag := "tag" + itoa(i)
			index++ // index
			index++ // type
			index++ // model
			if strings.HasPrefix(model, "GV600M") {
				index++ // raw data length
			}
			index++ // raw data
			deviceMask := int64(parseInt(next(), 16))
			if check(deviceMask, 0) {
				index++ // name
			}
			if check(deviceMask, 1) {
				setString(p, tag+"Id", next())
			}
			if check(deviceMask, 2) {
				index++ // status
			}
			if check(deviceMask, 3) {
				index++ // battery level
			}
			if check(deviceMask, 4) {
				if s := next(); s != "" {
					p.Set(tag+"Temp", parseDouble(s))
				}
			}
			if check(deviceMask, 5) {
				if s := next(); s != "" {
					p.Set(tag+"Humidity", parseInt(s, 10))
				}
			}
			for bit := 7; bit <= 12; bit++ { // input/output .. magnet
				if check(deviceMask, bit) {
					index++
				}
			}
			if check(deviceMask, 13) {
				if s := next(); s != "" {
					p.Set(tag+"Battery", parseInt(s, 10))
				}
			}
			if check(deviceMask, 14) {
				index++ // relay
			}
		}
	}

	return positions
}

func (d *decoder) decodeIgn(v []string, typ string) []*protocol.Position {
	index := 1 // header
	protocolVersion := v[index]
	index++
	if !d.session(v[index]) {
		return nil
	}
	index++
	p := d.newPosition()

	model := d.model(protocolVersion)
	if strings.HasPrefix(model, "GV500") {
		index++ // vin
	}
	index++ // device name
	if model == "CV200" || strings.HasPrefix(typ, "V") && matches(model, reModelIgnVirtual) {
		index++ // reserved
		index++ // report type
	} else if strings.HasPrefix(typ, "V") && model == "GV50M" {
		index++ // virtual ignition mode
	}
	index++ // duration of ignition on/off

	index = decodeLocationValues(p, model, v, index)

	p.Set(protocol.KeyIgnition, strings.Contains(typ, "GN"))
	setHours(p, v[index])
	index++
	if s := v[index]; s != "" {
		p.Set(protocol.KeyOdometer, parseDouble(s)*1000)
	}

	d.sendTime(p, parseDate(v[len(v)-2]))
	return []*protocol.Position{p}
}

var patternLsw = newPattern().
	text("+RESP:").expression("GT[LT]SW,").
	expression("(?:.{6}|.{10})?,"). // protocol version
	number("(d{15}|x{14}),").       // imei
	expression("[^,]*,").           // device name
	number("[01],").                // type
	number("([01]),").              // state
	expression(patternLocation).
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeLsw(sentence string) []*protocol.Position {
	pr := newParser(patternLsw, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	input := "2"
	if strings.Contains(sentence, "LSW") {
		input = "1"
	}
	state, ok := pr.nextInt()
	if !ok {
		throw("NullPointerException")
	}
	p.Set(protocol.PrefixIn+input, state == 1)
	decodeLocationParser(p, pr)
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

var patternIda = newPattern().
	text("+RESP:GTIDA,").
	expression("(?:.{6}|.{10})?,"). // protocol version
	number("(d{15}|x{14}),").       // imei
	expression("[^,]*,,").          // device name
	number("([^,]+),").             // rfid
	expression("[01],").            // report type
	number("1,").                   // count
	expression(patternLocation).
	number("(d+.d),"). // odometer
	text(",,,,").
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeIda(sentence string) []*protocol.Position {
	pr := newParser(patternIda, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	if s, _ := pr.next(); s != "" {
		setString(p, protocol.KeyDriverUniqueID, s)
	}
	decodeLocationParser(p, pr)
	odometer, ok := pr.nextDouble()
	if !ok {
		throw("NullPointerException")
	}
	p.Set(protocol.KeyOdometer, odometer*1000)
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

var patternWif = newPattern().
	text("+RESP:GTWIF,").
	expression("(?:.{6}|.{10})?,").      // protocol version
	number("(d{15}|x{14}),").            // imei
	expression("[^,]*,").                // device name
	number("(d+),").                     // count
	number("((?:x{12},-?d+,,,,)+),,,,"). // wifi
	number("(d{1,3}),").                 // battery
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

var patternWifi = regexp.MustCompile(`([0-9a-fA-F]{12}),(-?\d+),,,,`)

func (d *decoder) decodeWif(sentence string) []*protocol.Position {
	pr := newParser(patternWif, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	getLastLocation(p, nil)

	network := protocol.Network{}
	pr.nextInt() // count
	data, _ := pr.next()
	for _, m := range patternWifi.FindAllStringSubmatch(data, -1) {
		network.WifiPoints = append(network.WifiPoints,
			protocol.WifiAccessPoint{MAC: formatMac(m[1]), Signal: parseInt(m[2], 10)})
	}
	p.Network = &network

	v, ok := pr.nextInt()
	setInt(p, protocol.KeyBatteryLevel, v, ok)
	return []*protocol.Position{p}
}

var patternGsm = newPattern().
	text("+RESP:GTGSM,").
	expression("(?:.{6}|.{10})?,").      // protocol version
	number("(d{15}|x{14}),").            // imei
	expression("(?:STR|CTN|NMR|RTL),").  // fix type
	expression("(.*)").                  // cells
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeGsm(sentence string) []*protocol.Position {
	pr := newParser(patternGsm, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	getLastLocation(p, nil)

	network := protocol.Network{}
	data := javaSplit(pr.nextString(), ",")
	for i := 0; i < 6; i++ {
		if data[i*6] != "" {
			network.CellTowers = append(network.CellTowers, protocol.CellTower{
				MCC: parseInt(data[i*6], 10), MNC: parseInt(data[i*6+1], 10),
				LAC: int64(parseInt(data[i*6+2], 16)), CellID: int64(parseInt(data[i*6+3], 16)),
				Signal: parseInt(data[i*6+4], 10)})
		}
	}
	p.Network = &network
	return []*protocol.Position{p}
}

var patternPna = newPattern().
	text("+RESP:GT").expression("P[NF]A,").
	expression("(?:.{6}|.{10})?,").      // protocol version
	number("(d{15}|x{14}),").            // imei
	expression("[^,]*,").                // device name
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodePna(sentence string) []*protocol.Position {
	pr := newParser(patternPna, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	getLastLocation(p, nil)
	if strings.Contains(sentence, "PNA") {
		p.AddAlarm(protocol.AlarmPowerOn)
	} else {
		p.AddAlarm(protocol.AlarmPowerOff)
	}
	return []*protocol.Position{p}
}

var patternDar = newPattern().
	text("+RESP:GTDAR,").
	expression("(?:.{6}|.{10})?,"). // protocol version
	number("(d{15}|x{14}),").       // imei
	expression("[^,]*,").           // device name
	number("(d),").                 // warning type
	number("(d{1,2}),,,").          // fatigue degree
	expression(patternLocation).
	any().
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeDar(sentence string) []*protocol.Position {
	pr := newParser(patternDar, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	warningType, ok1 := pr.nextInt()
	fatigueDegree, ok2 := pr.nextInt()
	if !ok1 || !ok2 {
		throw("NullPointerException")
	}
	if warningType == 1 {
		p.AddAlarm(protocol.AlarmFatigueDriving)
		p.Set("fatigueDegree", fatigueDegree)
	} else {
		p.Set("warningType", warningType)
	}
	decodeLocationParser(p, pr)
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

var patternDtt = newPattern().
	text("+RESP:GTDTT,").
	expression("(?:.{6}|.{10})?,").      // protocol version
	number("(d{15}|x{14}),").            // imei
	expression("[^,]*,,,").              // device name
	number("d,").                        // data type
	number("d+,").                       // data length
	number("(x+),").                     // data
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeDtt(sentence string) []*protocol.Position {
	pr := newParser(patternDtt, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	getLastLocation(p, nil)

	raw, err := hex.DecodeString(pr.nextString())
	if err != nil {
		throw("DecoderException")
	}
	data := string(raw)
	if strings.Contains(data, "COMB") {
		parts := javaSplit(data, ",")
		p.Set(protocol.KeyFuel, parseDouble(parts[2]))
	} else {
		setString(p, protocol.KeyResult, data)
	}
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

var patternBaa = newPattern().
	text("+RESP:GTBAA,").
	expression("(?:.{6}|.{10})?,").  // protocol version
	number("(d{15}|x{14}),").        // imei
	expression("[^,]*,").            // device name
	number("x+,").                   // index
	number("d,").                    // accessory type
	number("d,").                    // accessory model
	number("x+,").                   // alarm type
	number("(x{4}),").               // append mask
	expression("((?:[^,]+,){0,6})"). // accessory optionals
	expression(patternLocation).
	any().
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeBaa(sentence string) []*protocol.Position {
	pr := newParser(patternBaa, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	m, ok := pr.nextHexInt()
	if !ok {
		throw("NullPointerException")
	}
	mask := int64(m)
	values := javaSplit(pr.nextString(), ",")
	index := 0
	next := func() string { s := values[index]; index++; return s }
	if check(mask, 0) {
		setString(p, "accessoryName", next())
	}
	if check(mask, 1) {
		setString(p, "accessoryMac", next())
	}
	if check(mask, 2) {
		p.Set("accessoryStatus", parseInt(next(), 10))
	}
	if check(mask, 3) {
		p.Set("accessoryVoltage", float64(parseInt(next(), 10))/1000.0)
	}
	if check(mask, 4) {
		p.Set("accessoryTemp", parseInt(next(), 10))
	}
	if check(mask, 5) {
		p.Set("accessoryHumidity", parseInt(values[index], 10))
	}
	decodeLocationParser(p, pr)
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

var patternBid = newPattern().
	text("+RESP:GTBID,").
	expression("(?:.{6}|.{10})?,").  // protocol version
	number("(d{15}|x{14}),").        // imei
	expression("[^,]*,").            // device name
	number("d,").                    // count
	number("d,").                    // accessory model
	number("(x{4}),").               // append mask
	expression("((?:[^,]+,){0,2})"). // accessory optionals
	expression(patternLocation).
	any().
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeBid(sentence string) []*protocol.Position {
	pr := newParser(patternBid, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	m, ok := pr.nextHexInt()
	if !ok {
		throw("NullPointerException")
	}
	mask := int64(m)
	values := javaSplit(pr.nextString(), ",")
	index := 0
	if check(mask, 1) {
		setString(p, "accessoryMac", values[index])
		index++
	}
	if check(mask, 3) {
		p.Set("accessoryVoltage", float64(parseInt(values[index], 10))/1000.0)
	}
	decodeLocationParser(p, pr)
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

var patternLsa = newPattern().
	text("+RESP:GTLSA,").
	expression("(?:.{6}|.{10})?,"). // protocol version
	number("(d{15}|x{14}),").       // imei
	expression("[^,]*,").           // device name
	number("d,").                   // event state 1
	number("d,").                   // event state 2
	number("d+,").                  // number
	expression(patternLocation).
	number("d+,").                       // bit error rate
	number("(d),").                      // light level
	number("(d+),").                     // battery level
	number("[01],").                     // mode selection
	number("[01]?,").                    // movement status
	number("(-?d+.d)?,").                // temperature
	number("(dddd)(dd)(dd)").            // date (yyyymmdd)
	number("(dd)(dd)(dd)").optionalN(2). // time (hhmmss)
	text(",").
	number("(xxxx)"). // count number
	text("$").optional().
	compile()

func (d *decoder) decodeLsa(sentence string) []*protocol.Position {
	pr := newParser(patternLsa, sentence)
	p := d.initPosition(pr)
	if p == nil {
		return nil
	}
	decodeLocationParser(p, pr)
	v, ok := pr.nextInt()
	setInt(p, "lightLevel", v, ok)
	v, ok = pr.nextInt()
	setInt(p, protocol.KeyBatteryLevel, v, ok)
	if f, ok := pr.nextDouble(); ok {
		p.Set(protocol.PrefixTemp+"1", f)
	}
	d.decodeDeviceTime(p, pr)
	return []*protocol.Position{p}
}

func (d *decoder) decodeLbs(v []string) []*protocol.Position {
	index := 1 // header
	index++    // protocol version
	if !d.session(v[index]) {
		return nil
	}
	index++
	p := d.newPosition()
	next := func() string { s := v[index]; index++; return s }

	index += 3 // device name, trigger type, report type
	p.Set(protocol.KeyBatteryLevel, parseInt(next(), 10))
	index += 5 // reserved, motion status, reserved, reserved, component expansion mask

	network := protocol.Network{}
	for i := 0; i <= 6; i++ {
		if v[index+1] != "" {
			network.CellTowers = append(network.CellTowers, protocol.CellTower{
				MCC: parseInt(next(), 10), MNC: parseInt(next(), 10),
				LAC: int64(parseInt(next(), 16)), CellID: int64(parseInt(next(), 16)),
				Signal: parseInt(next(), 10)})
		} else {
			index += 5 // empty
		}
		index++ // reserved
	}
	p.Network = &network

	t := parseDate(v[len(v)-2])
	getLastLocation(p, &t)
	return []*protocol.Position{p}
}

func (d *decoder) decodeDat(v []string) []*protocol.Position {
	index := 1 // header
	protocolVersion := v[index]
	index++
	if !d.session(v[index]) {
		return nil
	}
	index++

	model := d.model(protocolVersion)
	p := d.newPosition()

	index += 4 // device name, report type, reserved, reserved

	setString(p, "data", v[index])
	index++

	decodeLocationValues(p, model, v, index)

	d.sendTime(p, parseDate(v[len(v)-2]))
	return []*protocol.Position{p}
}

func (d *decoder) decodeBasic(v []string, typ string) *protocol.Position {
	index := 1 // header
	protocolVersion := v[index]
	index++

	if !d.session(v[index]) {
		return nil
	}
	index++
	p := d.newPosition()

	model := d.model(protocolVersion)

	if matches(v[index+2], reXDigit12) {
		reportType := parseInt(v[index+2], 16)
		switch typ {
		case "STR", "CTN":
			battery := v[index+5]
			if matches(model, reModelGL5x0) && battery != "" {
				p.Set(protocol.KeyBatteryLevel, parseInt(battery, 10))
			}
		case "NMR":
			p.Set(protocol.KeyMotion, reportType == 1)
		case "DIS":
			p.Set(protocol.PrefixIn+itoa(reportType/0x10), reportType%0x10 == 1)
		case "IGL":
			ignitionOnValue := 1
			if matches(model, reModelIgnZero) {
				ignitionOnValue = 0
			}
			p.Set(protocol.KeyIgnition, reportType%0x10 == ignitionOnValue)
		case "HBM":
			switch reportType % 0x10 {
			case 0, 3:
				p.AddAlarm(protocol.AlarmBraking)
			case 1, 4:
				p.AddAlarm(protocol.AlarmAcceleration)
			case 2:
				p.AddAlarm(protocol.AlarmCornering)
			}
		}
	}

	for index+2 < len(v) {
		if matches(v[index], reCoordinate) && matches(v[index+1], reCoordinate) {
			index -= 4
			next := func() string { s := v[index]; index++; return s }
			p.Valid = true
			p.Set(protocol.KeyHDOP, parseInt(next(), 10))
			speedKph(p, parseDouble(next()))
			p.Course = float64(parseInt(next(), 10))
			p.Altitude = parseDouble(next())
			p.Longitude = parseDouble(next())
			p.Latitude = parseDouble(next())
			setTime(p, parseDate(next()))
			break
		}
		index++
	}
	if !p.Has(protocol.KeyHDOP) {
		getLastLocation(p, nil)
		index = 2
	}

	for index+3 < len(v) {
		if matches(v[index], reDigit4) && matches(v[index+1], reDigit4) &&
			matches(v[index+2], reXDigit4) && matches(v[index+3], reXDigit48) {
			mcc := parseInt(v[index], 10)
			mnc := parseInt(v[index+1], 10)
			lac := parseInt(v[index+2], 16)
			cid := parseLong(v[index+3], 16)
			index += 4
			p.Network = &protocol.Network{CellTowers: []protocol.CellTower{
				{MCC: mcc, MNC: mnc, LAC: int64(lac), CellID: cid}}}
			break
		}
		index++
	}

	index = len(v) - 2
	if len(v[index]) == 14 {
		d.sendTime(p, parseDate(v[index]))
		if p.Has(protocol.KeyHDOP) && matches(v[index-1], reDigit13) {
			p.Set(protocol.KeyBatteryLevel, parseInt(v[index-1], 10))
		}
	}

	switch typ {
	case "SOS":
		p.AddAlarm(protocol.AlarmSOS)
	case "SPD":
		p.AddAlarm(protocol.AlarmOverspeed)
	case "TOW":
		p.AddAlarm(protocol.AlarmTow)
	case "IDL":
		p.AddAlarm(protocol.AlarmIdle)
	case "PNA":
		p.AddAlarm(protocol.AlarmPowerOn)
	case "PFA":
		p.AddAlarm(protocol.AlarmPowerOff)
	case "EPN", "MPN":
		p.AddAlarm(protocol.AlarmPowerRestored)
	case "EPF", "MPF":
		p.AddAlarm(protocol.AlarmPowerCut)
	case "BPL":
		p.AddAlarm(protocol.AlarmLowBattery)
	case "STT":
		p.AddAlarm(protocol.AlarmMovement)
	case "SWG":
		p.AddAlarm(protocol.AlarmGeofence)
	case "TMP", "TEM":
		p.AddAlarm(protocol.AlarmTemperature)
	case "JDR", "JDS":
		p.AddAlarm(protocol.AlarmJamming)
	}

	if len(p.Attributes) > 0 || p.Network != nil {
		return p
	}
	return nil
}

// stripTrailingDollar is sentence.replaceAll("\\$$", ""): Java '$' also
// matches before a final line terminator.
func stripTrailingDollar(s string) string {
	for _, term := range []string{"", "\r\n", "\n", "\r"} {
		if strings.HasSuffix(s, "$"+term) {
			return s[:len(s)-len(term)-1] + term
		}
	}
	return s
}

// decodeText is Gl200TextProtocolDecoder.decode.
func (d *decoder) decodeText(frame []byte) {
	sentence := stripTrailingDollar(string(frame))

	typeIndex := strings.Index(sentence, ":GT")
	if typeIndex < 0 {
		return
	}

	values := javaSplit(sentence, ",")

	typ := substring(sentence, typeIndex+3, typeIndex+6)
	if strings.HasPrefix(sentence, "+ACK") {
		if p := d.decodeAck(values); p != nil {
			d.add(p)
		}
	} else {
		var result []*protocol.Position
		switch typ {
		case "INF":
			result = d.decodeInf(values)
		case "OBD":
			result = d.decodeObd(sentence)
		case "CAN":
			result = d.decodeCan(values)
		case "FRI", "ERI", "GEO", "RTL", "DOG":
			result = d.decodeFri(values)
		case "IGN", "IGF", "VGN", "VGF":
			result = d.decodeIgn(values, typ)
		case "LSW", "TSW":
			result = d.decodeLsw(sentence)
		case "IDA":
			result = d.decodeIda(sentence)
		case "WIF":
			result = d.decodeWif(sentence)
		case "GSM":
			result = d.decodeGsm(sentence)
		case "VER":
			result = d.decodeVer(sentence)
		case "PNA", "PFA":
			result = d.decodePna(sentence)
		case "DAR":
			result = d.decodeDar(sentence)
		case "DTT":
			result = d.decodeDtt(sentence)
		case "BAA":
			result = d.decodeBaa(sentence)
		case "BID":
			result = d.decodeBid(sentence)
		case "LSA":
			result = d.decodeLsa(sentence)
		case "LBS":
			result = d.decodeLbs(values)
		case "DAT":
			result = d.decodeDat(values)
		}

		if result == nil {
			if p := d.decodeBasic(values, typ); p != nil {
				result = []*protocol.Position{p}
			}
		}

		for _, p := range result {
			setString(p, protocol.KeyType, typ)
		}
		d.add(result...)
	}

	if d.ack {
		d.res.Responses = append(d.res.Responses, []byte("+SACK:"+values[len(values)-1]+"$"))
	}
}
