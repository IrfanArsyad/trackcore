package location

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Reverse geocoding providers (TC-22-001) — ports of upstream
// org.traccar.geocoder.* (Traccar v6.17.0, Apache-2.0, commit
// 45ae7321fe56688ca26f2f5b62e6dbb7a4737562): request URL layout and
// response parsing follow the upstream classes named in each comment.

// provider builds the request URL and parses the JSON response.
type provider struct {
	name string
	// buildURL returns the request URL for lat/lon/language.
	buildURL func(base, key, lang string, lat, lon float64) (string, error)
	// parse extracts an Address (nil when the response holds none) and an
	// optional provider error message.
	parse func(body []byte) (*Address, string, error)
	// keyRequired reports whether a key must be configured.
	keyRequired bool
	// offline computes the address locally (no HTTP), e.g. plus codes.
	offline func(lat, lon float64) string
}

// ErrUnknownProvider is returned for unsupported provider names.
var ErrUnknownProvider = errors.New("location: unknown geocoder provider")

// UpstreamInventory lists every upstream geocoder type with its status in
// TrackCore (parity record for TC-22-001).
var UpstreamInventory = map[string]string{
	"nominatim": "implemented", "locationiq": "implemented", "google": "implemented",
	"opencage": "implemented", "mapquest": "implemented", "here": "implemented",
	"tomtom": "implemented", "geoapify": "implemented", "geocodejson": "implemented",
	"positionstack": "implemented", "bingmaps": "implemented", "mapbox": "implemented",
	"maptiler": "implemented", "custom": "implemented (TrackCore URL template)",
	"pluscodes": "implemented (offline Open Location Code)", "gisgraphy": "implemented",
	"factual":     "implemented (parity only: Factual API discontinued after the 2020 Foursquare merger)",
	"geocodefarm": "implemented", "geocodexyz": "implemented", "ban": "implemented",
	"mapmyindia": "implemented", "autonavi": "implemented (WGS-84 → GCJ-02)", "baidu": "implemented (WGS-84 → GCJ-02)",
	"tencent": "implemented (WGS-84 → GCJ-02)", "mygeocode": "implemented",
}

// ProviderNames returns the implemented provider names (sorted).
func ProviderNames() []string {
	out := make([]string, 0, len(providers))
	for n := range providers {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func f6(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }

func withQuery(base string, params [][2]string) (string, error) {
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("location: invalid provider URL: %w", err)
	}
	q := u.Query()
	for _, p := range params {
		if p[1] != "" {
			q.Set(p[0], p[1])
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

// ---- JSON helpers (upstream JsonGeocoder.readValue/readObject/readArray)

type jobj = map[string]any

func decode(body []byte) (jobj, error) {
	var m jobj
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("location: invalid provider response: %w", err)
	}
	return m, nil
}

func str(m jobj, key string) string {
	if m == nil {
		return ""
	}
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64) // OpenCage readString: numbers as text
	}
	return ""
}

func obj(m jobj, key string) jobj {
	if m == nil {
		return nil
	}
	o, _ := m[key].(map[string]any)
	return o
}

func arr(m jobj, key string) []any {
	if m == nil {
		return nil
	}
	a, _ := m[key].([]any)
	return a
}

func first(a []any) jobj {
	if len(a) == 0 {
		return nil
	}
	o, _ := a[0].(map[string]any)
	return o
}

func strs(m jobj, key string) []string {
	var out []string
	for _, v := range arr(m, key) {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ---- parsers

// NominatimGeocoder.parseAddress (also LocationIQ).
func parseNominatim(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(m, "address")
	if r == nil {
		return nil, str(m, "error"), nil
	}
	a := &Address{FormattedAddress: str(m, "display_name"), House: str(r, "house_number"), Street: str(r, "road"),
		Suburb: str(r, "suburb"), State: str(r, "state"), Postcode: str(r, "postcode"),
		Country: strings.ToUpper(str(r, "country_code"))}
	switch {
	case str(r, "village") != "":
		a.Settlement = str(r, "village")
	case str(r, "town") != "":
		a.Settlement = str(r, "town")
	case str(r, "city") != "":
		a.Settlement = str(r, "city")
	}
	if a.District = str(r, "state_district"); a.District == "" {
		a.District = str(r, "region")
	}
	return a, "", nil
}

// GoogleGeocoder.parseAddress.
func parseGoogle(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	res := first(arr(m, "results"))
	if res == nil {
		return nil, or(str(m, "error_message"), str(m, "status")), nil
	}
	a := &Address{FormattedAddress: str(res, "formatted_address")}
	for _, c := range arr(res, "address_components") {
		comp, _ := c.(map[string]any)
		value := str(comp, "short_name")
	types:
		for _, t := range strs(comp, "types") {
			switch t {
			case "street_number":
				a.House = value
				break types
			case "route":
				a.Street = value
				break types
			case "locality":
				a.Settlement = value
				break types
			case "administrative_area_level_2":
				a.District = value
				break types
			case "administrative_area_level_1":
				a.State = value
				break types
			case "country":
				a.Country = value
				break types
			case "postal_code":
				a.Postcode = value
				break types
			}
		}
	}
	return a, "", nil
}

// OpenCageGeocoder.parseAddress.
func parseOpenCage(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	res := first(arr(m, "results"))
	loc := obj(res, "components")
	if loc == nil {
		return nil, str(obj(m, "status"), "message"), nil
	}
	a := &Address{FormattedAddress: str(res, "formatted"), Street: str(loc, "road"), Suburb: str(loc, "suburb"),
		District: str(loc, "county"), State: str(loc, "state"), Postcode: str(loc, "postcode"),
		Country: strings.ToUpper(str(loc, "country_code"))}
	if v := str(loc, "building"); v != "" {
		a.House = v
	}
	if v := str(loc, "house_number"); v != "" {
		a.House = v
	}
	if v := str(loc, "city"); v != "" {
		a.Settlement = v
	}
	if v := str(loc, "city_district"); v != "" {
		a.Settlement = v
	}
	return a, "", nil
}

// MapQuestGeocoder.parseAddress.
func parseMapQuest(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	loc := first(arr(first(arr(m, "results")), "locations"))
	if loc == nil {
		return nil, strings.Join(strs(obj(m, "info"), "messages"), "; "), nil
	}
	return &Address{Street: str(loc, "street"), Settlement: str(loc, "adminArea5"), District: str(loc, "adminArea4"),
		State: str(loc, "adminArea3"), Country: strings.ToUpper(str(loc, "adminArea1")), Postcode: str(loc, "postalCode")}, "", nil
}

// HereGeocoder.parseAddress.
func parseHere(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(first(arr(m, "items")), "address")
	if r == nil {
		return nil, str(m, "title"), nil
	}
	return &Address{FormattedAddress: str(r, "label"), House: str(r, "houseNumber"), Street: str(r, "street"),
		Settlement: str(r, "city"), District: str(r, "district"), State: str(r, "state"),
		Country: strings.ToUpper(str(r, "countryCode")), Postcode: str(r, "postalCode")}, "", nil
}

// TomTomGeocoder.parseAddress.
func parseTomTom(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := obj(first(arr(m, "addresses")), "address")
	if r == nil {
		return nil, str(m, "errorText"), nil
	}
	return &Address{House: str(r, "streetNumber"), Street: str(r, "street"), Settlement: str(r, "municipality"),
		District: str(r, "municipalitySubdivision"), State: str(r, "countrySubdivision"),
		Country: strings.ToUpper(str(r, "country")), Postcode: str(r, "postalCode")}, "", nil
}

// GeoapifyGeocoder.parseAddress.
func parseGeoapify(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := first(arr(m, "results"))
	if r == nil {
		return nil, str(m, "message"), nil
	}
	formatted := str(m, "formatted") // upstream reads the top-level key
	if formatted == "" {
		formatted = str(r, "formatted")
	}
	return &Address{FormattedAddress: formatted, House: str(r, "housenumber"), Street: str(r, "street"),
		Suburb: str(r, "suburb"), Settlement: str(r, "city"), District: str(r, "district"), State: str(r, "state"),
		Country: strings.ToUpper(str(r, "country_code")), Postcode: str(r, "postcode")}, "", nil
}

// GeocodeJsonGeocoder.parseAddress (Photon and other GeocodeJSON servers).
func parseGeocodeJSON(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	p := obj(first(arr(m, "features")), "properties")
	if p == nil {
		return nil, str(m, "message"), nil
	}
	return &Address{FormattedAddress: str(p, "label"), House: str(p, "housenumber"), Street: str(p, "street"),
		Settlement: str(p, "city"), District: str(p, "district"), State: str(p, "state"),
		Country: strings.ToUpper(str(p, "countrycode")), Postcode: str(p, "postcode")}, "", nil
}

// PositionStackGeocoder.parseAddress.
func parsePositionStack(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	r := first(arr(m, "data"))
	if r == nil {
		return nil, str(obj(m, "error"), "message"), nil
	}
	return &Address{FormattedAddress: str(r, "label"), House: str(r, "number"), Street: str(r, "street"),
		Suburb: str(r, "neighbourhood"), Settlement: str(r, "locality"), State: str(r, "region"),
		Country: str(r, "country_code"), Postcode: str(r, "postal_code")}, "", nil
}

// BingMapsGeocoder.parseAddress.
func parseBing(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	loc := obj(first(arr(first(arr(m, "resourceSets")), "resources")), "address")
	if loc == nil {
		return nil, strings.Join(strs(m, "errorDetails"), "; "), nil
	}
	return &Address{Street: str(loc, "addressLine"), Settlement: str(loc, "locality"), District: str(loc, "adminDistrict2"),
		State: str(loc, "adminDistrict"), Country: strings.ToUpper(str(loc, "countryRegionIso2")),
		Postcode: str(loc, "postalCode"), FormattedAddress: str(loc, "formattedAddress")}, "", nil
}

// MapboxGeocoder.parseAddress.
func parseMapbox(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	features := arr(m, "features")
	if len(features) == 0 {
		return nil, str(m, "message"), nil
	}
	top := first(features)
	a := &Address{FormattedAddress: str(top, "place_name"), House: str(top, "address")}
	for _, f := range features {
		feat, _ := f.(map[string]any)
		value := str(feat, "text")
	types:
		for _, t := range strs(feat, "place_type") {
			switch t {
			case "address":
				a.Street = value
				break types
			case "neighborhood":
				a.Suburb = value
				break types
			case "postcode":
				a.Postcode = value
				break types
			case "locality":
				a.Settlement = value
				break types
			case "district", "place":
				a.District = value
				break types
			case "region":
				a.State = value
				break types
			case "country":
				a.Country = value
				break types
			}
		}
	}
	return a, "", nil
}

// MapTilerGeocoder.parseAddress.
func parseMapTiler(body []byte) (*Address, string, error) {
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	features := arr(m, "features")
	if len(features) == 0 {
		return nil, str(m, "message"), nil
	}
	a := &Address{}
	for _, f := range features {
		feat, _ := f.(map[string]any)
		types := strs(feat, "place_type")
		value := str(feat, "text")
		if len(types) > 0 {
			switch types[0] {
			case "street":
				a.Street = value
			case "city":
				a.Settlement = value
			case "county":
				a.District = value
			case "state":
				a.State = value
			case "country":
				a.Country = value
			}
		}
		if a.FormattedAddress == "" {
			a.FormattedAddress = str(feat, "place_name")
		}
	}
	return a, "", nil
}

// parseCustom accepts the response shapes of common self-hosted servers:
// Nominatim JSON, GeocodeJSON (Photon), a flat {"address"|"display_name"|
// "formatted": "..."} object, or a plain-text address.
func parseCustom(body []byte) (*Address, string, error) {
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return nil, "empty response", nil
	}
	if !strings.HasPrefix(trimmed, "{") {
		if len(trimmed) > 512 {
			trimmed = trimmed[:512]
		}
		return &Address{FormattedAddress: trimmed}, "", nil
	}
	m, err := decode(body)
	if err != nil {
		return nil, "", err
	}
	if obj(m, "address") != nil {
		return parseNominatim(body)
	}
	if len(arr(m, "features")) > 0 {
		return parseGeocodeJSON(body)
	}
	for _, k := range []string{"address", "display_name", "formatted", "label"} {
		if v := str(m, k); v != "" {
			return &Address{FormattedAddress: v}, "", nil
		}
	}
	return nil, str(m, "error"), nil
}

func expandTemplate(tpl, key, lang string, lat, lon float64) (string, error) {
	if !strings.Contains(tpl, "{lat}") || !strings.Contains(tpl, "{lon}") {
		return "", errors.New("location: custom geocoder URL must contain {lat} and {lon}")
	}
	r := strings.NewReplacer("{lat}", f6(lat), "{lon}", f6(lon),
		"{lang}", url.QueryEscape(lang), "{key}", url.QueryEscape(key))
	return r.Replace(tpl), nil
}

var providers = map[string]provider{
	// NominatimGeocoder.formatUrl
	"nominatim": {name: "nominatim", parse: parseNominatim,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://nominatim.openstreetmap.org/reverse"), [][2]string{{"format", "json"},
				{"lat", f6(lat)}, {"lon", f6(lon)}, {"zoom", "18"}, {"addressdetails", "1"}, {"key", key}, {"accept-language", lang}})
		}},
	// LocationIqGeocoder (Nominatim compatible API)
	"locationiq": {name: "locationiq", parse: parseNominatim, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://us1.locationiq.com/v1/reverse.php"), [][2]string{{"format", "json"},
				{"lat", f6(lat)}, {"lon", f6(lon)}, {"zoom", "18"}, {"addressdetails", "1"}, {"key", key}, {"accept-language", lang}})
		}},
	// GoogleGeocoder.formatUrl
	"google": {name: "google", parse: parseGoogle,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://maps.googleapis.com/maps/api/geocode/json"), [][2]string{
				{"latlng", f6(lat) + "," + f6(lon)}, {"key", key}, {"language", lang}})
		}},
	// OpenCageGeocoder.formatUrl
	"opencage": {name: "opencage", parse: parseOpenCage, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(strings.TrimSuffix(or(base, "https://api.opencagedata.com/geocode/v1"), "/")+"/json", [][2]string{
				{"q", f6(lat) + "," + f6(lon)}, {"no_annotations", "1"}, {"key", key}, {"language", lang}})
		}},
	// MapQuestGeocoder.formatUrl
	"mapquest": {name: "mapquest", parse: parseMapQuest, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://www.mapquestapi.com/geocoding/v1/reverse"), [][2]string{
				{"key", key}, {"location", f6(lat) + "," + f6(lon)}})
		}},
	// HereGeocoder.formatUrl
	"here": {name: "here", parse: parseHere, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://revgeocode.search.hereapi.com/v1/revgeocode"), [][2]string{
				{"types", "address"}, {"limit", "1"}, {"at", f6(lat) + "," + f6(lon)}, {"apiKey", key}, {"lang", lang}})
		}},
	// TomTomGeocoder.formatUrl
	"tomtom": {name: "tomtom", parse: parseTomTom, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			b := strings.TrimSuffix(or(base, "https://api.tomtom.com/search/2/reverseGeocode"), "/")
			return withQuery(b+"/"+f6(lat)+","+f6(lon)+".json", [][2]string{{"key", key}, {"language", lang}})
		}},
	// GeoapifyGeocoder.formatUrl
	"geoapify": {name: "geoapify", parse: parseGeoapify, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://api.geoapify.com/v1/geocode/reverse"), [][2]string{{"format", "json"},
				{"lat", f6(lat)}, {"lon", f6(lon)}, {"apiKey", key}, {"lang", lang}})
		}},
	// GeocodeJsonGeocoder.formatUrl (Photon default)
	"geocodejson": {name: "geocodejson", parse: parseGeocodeJSON,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://photon.komoot.io/reverse"), [][2]string{
				{"lat", f6(lat)}, {"lon", f6(lon)}, {"key", key}, {"lang", lang}})
		}},
	// PositionStackGeocoder.formatUrl
	"positionstack": {name: "positionstack", parse: parsePositionStack, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			return withQuery(or(base, "https://api.positionstack.com/v1/reverse"), [][2]string{
				{"access_key", key}, {"query", f6(lat) + "," + f6(lon)}})
		}},
	// BingMapsGeocoder (url + "/Locations/%f,%f?key=...&include=ciso2")
	"bingmaps": {name: "bingmaps", parse: parseBing, keyRequired: true,
		buildURL: func(base, key, _ string, lat, lon float64) (string, error) {
			b := strings.TrimSuffix(or(base, "https://dev.virtualearth.net/REST/v1"), "/")
			return withQuery(b+"/Locations/"+f6(lat)+","+f6(lon), [][2]string{{"key", key}, {"include", "ciso2"}})
		}},
	// MapboxGeocoder.formatUrl (lon,lat order)
	"mapbox": {name: "mapbox", parse: parseMapbox, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			b := strings.TrimSuffix(or(base, "https://api.mapbox.com/geocoding/v5/mapbox.places"), "/")
			return withQuery(b+"/"+f6(lon)+","+f6(lat)+".json", [][2]string{{"access_token", key}, {"language", lang}})
		}},
	// MapTilerGeocoder (lon,lat order)
	"maptiler": {name: "maptiler", parse: parseMapTiler, keyRequired: true,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			b := strings.TrimSuffix(or(base, "https://api.maptiler.com/geocoding"), "/")
			return withQuery(b+"/"+f6(lon)+","+f6(lat)+".json", [][2]string{{"key", key}, {"language", lang}})
		}},
	// TrackCore custom URL template provider
	"custom": {name: "custom", parse: parseCustom,
		buildURL: func(base, key, lang string, lat, lon float64) (string, error) {
			return expandTemplate(base, key, lang, lat, lon)
		}},
}
