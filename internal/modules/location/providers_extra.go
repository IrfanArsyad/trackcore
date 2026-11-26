package location

import (
	"math"
	"strings"
)

// Remaining upstream geocoders (Traccar v6.17.0 org.traccar.geocoder.*,
// Apache-2.0, commit 45ae7321): URL layout and parsing as in the classes
// named in each comment.

func init() {
	for name, p := range extraProviders {
		providers[name] = p
	}
}

func firstNonEmpty(m jobj, keys ...string) string {
	for _, k := range keys {
		if v := str(m, k); v != "" {
			return v
		}
	}
	return ""
}

// GisgraphyGeocoder.parseAddress (country code kept as returned, as upstream).
func parseGisgraphy(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := first(arr(m, "result"))
	if r == nil {
		return nil, str(m, "message"), nil
	}
	return &Address{Street: str(r, "streetName"), Settlement: str(r, "city"), State: str(r, "state"),
		Country: str(r, "countryCode"), FormattedAddress: str(r, "formatedFull")}, "", nil
}

// BanGeocoder: GeocodeJSON response, country forced to FR.
func parseBan(body []byte) (*Address, string, error) {
	a, msg, err := parseGeocodeJSON(body)
	if a != nil {
		a.Country = "FR"
	}
	return a, msg, err
}

// GeocodeFarmGeocoder.parseAddress: RESULTS.result."0".
func parseGeocodeFarm(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(obj(obj(m, "RESULTS"), "result"), "0")
	if r == nil {
		return nil, str(obj(obj(m, "RESULTS"), "STATUS"), "status"), nil
	}
	return &Address{FormattedAddress: str(r, "formatted_address"), House: str(r, "house_number"), Street: str(r, "street_name"),
		Settlement: str(r, "locality"), State: str(r, "admin_1"), Country: str(r, "country"), Postcode: str(r, "postal_code")}, "", nil
}

// GeocodeXyzGeocoder.parseAddress: flat object.
func parseGeocodeXyz(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	if e := obj(m, "error"); e != nil {
		return nil, str(e, "description"), nil
	}
	a := &Address{House: str(m, "stnumber"), Street: str(m, "staddress"), Settlement: str(m, "city"),
		State: str(m, "region"), Country: str(m, "prov"), Postcode: str(m, "postal")}
	if *a == (Address{}) {
		return nil, "", nil
	}
	return a, "", nil
}

// MapmyIndiaGeocoder.parseAddress (empty strings fall through to the next key).
func parseMapmyIndia(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := first(arr(m, "results"))
	if r == nil {
		return nil, str(m, "error"), nil
	}
	return &Address{FormattedAddress: str(r, "formatted_address"),
		House:      firstNonEmpty(r, "house_number", "house_name"),
		Street:     str(r, "street"),
		Suburb:     firstNonEmpty(r, "locality", "sublocality", "subsublocality"),
		Settlement: firstNonEmpty(r, "city", "village"),
		District:   firstNonEmpty(r, "district", "subDistrict"),
		State:      str(r, "state"), Postcode: str(r, "pincode")}, "", nil
}

// AutoNaviGeocoder.parseAddress (+ parseError "info").
func parseAutoNavi(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	rg := obj(m, "regeocode")
	if rg == nil {
		return nil, str(m, "info"), nil
	}
	a := &Address{FormattedAddress: str(rg, "formatted_address")}
	if ac := obj(rg, "addressComponent"); ac != nil {
		house := str(obj(ac, "building"), "name")
		if house == "" {
			house = str(first(arr(rg, "aois")), "name")
		}
		if house == "" {
			house = str(first(arr(rg, "pois")), "name")
		}
		a.House = house
		a.Street = str(obj(ac, "streetNumber"), "street")
		a.Suburb, a.District = str(ac, "township"), str(ac, "district")
		a.Settlement, a.State, a.Country = str(ac, "city"), str(ac, "province"), str(ac, "country")
	}
	return a, "", nil
}

// BaiduGeocoder.parseAddress (+ parseError "message").
func parseBaidu(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(m, "result")
	if r == nil {
		return nil, str(m, "message"), nil
	}
	a := &Address{FormattedAddress: str(r, "formatted_address"), House: str(first(arr(r, "pois")), "name")}
	if ac := obj(r, "addressComponent"); ac != nil {
		a.Street, a.Suburb, a.District = str(ac, "street"), str(ac, "town"), str(ac, "district")
		a.Settlement, a.State, a.Country = str(ac, "city"), str(ac, "province"), str(ac, "country")
	}
	return a, "", nil
}

// TencentGeocoder.parseAddress (+ parseError "message").
func parseTencent(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(m, "result")
	if r == nil {
		return nil, str(m, "message"), nil
	}
	a := &Address{FormattedAddress: str(r, "address"), House: str(first(arr(r, "pois")), "title")}
	if ac := obj(r, "address_component"); ac != nil {
		a.Street, a.District, a.Settlement = str(ac, "street"), str(ac, "district"), str(ac, "city")
		a.State, a.Country = str(ac, "province"), str(ac, "nation")
	}
	a.Suburb = str(obj(obj(r, "address_reference"), "town"), "title")
	return a, "", nil
}

// MyGeocodeGeocoder.parseAddress.
func parseMyGeocode(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(m, "result")
	if r == nil {
		return nil, str(m, "message"), nil
	}
	a := &Address{FormattedAddress: str(r, "formatted")}
	if c := obj(r, "components"); c != nil {
		a.House, a.Street, a.Suburb = str(c, "house_number"), str(c, "road"), str(c, "suburb")
		a.Settlement, a.District, a.State = str(c, "city"), str(c, "county"), str(c, "state")
		a.Postcode, a.Country = str(c, "postcode"), strings.ToUpper(str(c, "country_code"))
	}
	return a, "", nil
}

// FactualGeocoder.parseAddress (service discontinued; kept for parity).
func parseFactual(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	d := obj(obj(m, "response"), "data")
	if d == nil {
		return nil, str(m, "message"), nil
	}
	name := func(k string) string { return str(obj(d, k), "name") }
	return &Address{House: name("street_number"), Street: name("street_name"), Settlement: name("locality"),
		District: name("county"), State: name("region"), Country: name("country"), Postcode: name("postcode")}, "", nil
}

// ---------------------------------------------------------------- WGS-84 → GCJ-02

// WGS84ToGCJ02 ports upstream org.traccar.helper.CoordinateUtil: Chinese
// providers (AutoNavi, Baidu, Tencent) expect GCJ-02 ("Mars") coordinates.
func WGS84ToGCJ02(lat, lon float64) (float64, float64) {
	const radius, ee = 6378245.0, 0.00669342162296594323
	dLat := gcjLat(lat-35.0, lon-105.0)
	dLon := gcjLon(lat-35.0, lon-105.0)
	magic := math.Sin(lat / 180.0 * math.Pi)
	magic = 1 - ee*magic*magic
	sqrtMagic := math.Sqrt(magic)
	dLat = (dLat * 180.0) / ((radius * (1 - ee)) / (magic * sqrtMagic) * math.Pi)
	dLon = (dLon * 180.0) / (radius / sqrtMagic * math.Cos(lat/180.0*math.Pi) * math.Pi)
	return lat + dLat, lon + dLon
}

func gcjLon(lat, lon float64) float64 {
	off := 300.0 + lon + 2.0*lat + 0.1*lon*lon + 0.1*lon*lat + 0.1*math.Sqrt(math.Abs(lon))
	off += (20.0*math.Sin(6.0*lon*math.Pi) + 20.0*math.Sin(2.0*lon*math.Pi)) * 2.0 / 3.0
	off += (20.0*math.Sin(lon*math.Pi) + 40.0*math.Sin(lon/3.0*math.Pi)) * 2.0 / 3.0
	off += (150.0*math.Sin(lon/12.0*math.Pi) + 300.0*math.Sin(lon/30.0*math.Pi)) * 2.0 / 3.0
	return off
}

func gcjLat(lat, lon float64) float64 {
	off := -100.0 + 2.0*lon + 3.0*lat + 0.2*lat*lat + 0.1*lon*lat + 0.2*math.Sqrt(math.Abs(lon))
	off += (20.0*math.Sin(6.0*lon*math.Pi) + 20.0*math.Sin(2.0*lon*math.Pi)) * 2.0 / 3.0
	off += (20.0*math.Sin(lat*math.Pi) + 40.0*math.Sin(lat/3.0*math.Pi)) * 2.0 / 3.0
	off += (160.0*math.Sin(lat/12.0*math.Pi) + 320*math.Sin(lat*math.Pi/30.0)) * 2.0 / 3.0
	return off
}

// ---------------------------------------------------------------- Open Location Code

const olcAlphabet = "23456789CFGHJMPQRVWX"

// PlusCode encodes a 10-digit Open Location Code (upstream
// PlusCodesGeocoder uses com.google.openlocationcode with the default
// length 10); integer arithmetic as in the reference implementation.
func PlusCode(lat, lon float64) string {
	const (
		latMul = 8000 * 3125 // pair precision (8000) × grid rows^5
		lngMul = 8000 * 1024 // pair precision × grid columns^5
	)
	if lat > 90 {
		lat = 90
	} else if lat < -90 {
		lat = -90
	}
	for lon < -180 {
		lon += 360
	}
	for lon >= 180 {
		lon -= 360
	}
	if lat == 90 {
		lat -= 0.9 * 0.000125 // 0.9 × latitude precision of a 10-digit code
	}
	latVal := int64(math.Floor(math.Round((lat+90)*latMul*1e6) / 1e6))
	lngVal := int64(math.Floor(math.Round((lon+180)*lngMul*1e6) / 1e6))
	latVal /= 3125
	lngVal /= 1024
	rev := make([]byte, 0, 11)
	for i := 0; i < 5; i++ {
		rev = append(rev, olcAlphabet[lngVal%20], olcAlphabet[latVal%20])
		latVal /= 20
		lngVal /= 20
		if i == 0 {
			rev = append(rev, '+')
		}
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return string(rev)
}

var extraProviders = map[string]provider{
	// PlusCodesGeocoder: offline, the plus code is the address
	"pluscodes": {name: "pluscodes", offline: PlusCode},
	// GisgraphyGeocoder.formatUrl
	"gisgraphy": {name: "gisgraphy", parse: parseGisgraphy,
		buildURL: func(base, _, _ string, lat, lon float64) (string, error) {
			return withQuery(or(base, "http://services.gisgraphy.com/reversegeocoding/search"), [][2]string{
				{"format", "json"}, {"lat", f6(lat)}, {"lng", f6(lon)}, {"from", "1"}, {"to", "1"}})
		}},
	// BanGeocoder (GeocodeJSON at data.geopf.fr)
	"ban": {name: "ban", parse: parseBan,
		buildURL: func(base, _, _ string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://data.geopf.fr/geocodage/reverse"), [][2]string{{"lat", f6(lat)}, {"lon", f6(lon)}})
		}},
	// GeocodeFarmGeocoder.formatUrl
	"geocodefarm": {name: "geocodefarm", parse: parseGeocodeFarm,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://api.geocode.farm/reverse/"), [][2]string{
				{"lat", f6(lat)}, {"lon", f6(lon)}, {"key", key}, {"lang", lang}})
		}},
	// GeocodeXyzGeocoder.formatUrl
	"geocodexyz": {name: "geocodexyz", parse: parseGeocodeXyz,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			b := strings.TrimSuffix(or(base, "https://geocode.xyz"), "/")
			return withQuery(b+"/"+f6(lat)+","+f6(lon), [][2]string{{"geoit", "JSON"}, {"key", key}})
		}},
	// MapmyIndiaGeocoder (url + "/" + key + "/rev_geocode")
	"mapmyindia": {name: "mapmyindia", parse: parseMapmyIndia, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			b := strings.TrimSuffix(or(base, "https://apis.mapmyindia.com/advancedmaps/v1"), "/")
			return withQuery(b+"/"+key+"/rev_geocode", [][2]string{{"lat", f6(lat)}, {"lng", f6(lon)}})
		}},
	// AutoNaviGeocoder (GCJ-02, lon,lat order)
	"autonavi": {name: "autonavi", parse: parseAutoNavi, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			glat, glon := WGS84ToGCJ02(lat, lon)
			return withQuery(or(base, "https://restapi.amap.com/v3/geocode/regeo"), [][2]string{{"output", "json"},
				{"location", f6(glon) + "," + f6(glat)}, {"extensions", "all"}, {"key", key}})
		}},
	// BaiduGeocoder (GCJ-02)
	"baidu": {name: "baidu", parse: parseBaidu, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			glat, glon := WGS84ToGCJ02(lat, lon)
			params := [][2]string{{"output", "json"}, {"location", f6(glat) + "," + f6(glon)}, {"coordtype", "gcj02ll"},
				{"extensions_poi", "1"}, {"ak", key}}
			if lang != "" {
				params = append(params, [2]string{"language", lang}, [2]string{"language_auto", "1"})
			}
			return withQuery(or(base, "https://api.map.baidu.com/reverse_geocoding/v3/"), params)
		}},
	// TencentGeocoder (GCJ-02)
	"tencent": {name: "tencent", parse: parseTencent, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			glat, glon := WGS84ToGCJ02(lat, lon)
			return withQuery(or(base, "https://apis.map.qq.com/ws/geocoder/v1/"), [][2]string{
				{"location", f6(glat) + "," + f6(glon)}, {"get_poi", "1"}, {"output", "json"}, {"key", key}})
		}},
	// MyGeocodeGeocoder.formatUrl
	"mygeocode": {name: "mygeocode", parse: parseMyGeocode,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://api.mygeocode.com/v1/reverse"), [][2]string{
				{"lat", f6(lat)}, {"lon", f6(lon)}, {"key", key}, {"lang", lang}})
		}},
	// FactualGeocoder.formatUrl (KEY upper case, as upstream)
	"factual": {name: "factual", parse: parseFactual, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://api.factual.com/geotag"), [][2]string{
				{"latitude", f6(lat)}, {"longitude", f6(lon)}, {"KEY", key}})
		}},
}
