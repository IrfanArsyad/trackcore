package location

import (
	"regexp"
	"strings"
)

// Address is a parsed reverse-geocoding result — port of upstream
// org.traccar.geocoder.Address (Traccar v6.17.0, Apache-2.0).
type Address struct {
	Postcode         string `json:"postcode,omitempty"`
	Country          string `json:"country,omitempty"`
	State            string `json:"state,omitempty"`
	District         string `json:"district,omitempty"`
	Settlement       string `json:"settlement,omitempty"`
	Suburb           string `json:"suburb,omitempty"`
	Street           string `json:"street,omitempty"`
	House            string `json:"house,omitempty"`
	FormattedAddress string `json:"formattedAddress,omitempty"`
}

// DefaultAddressFormat is the upstream default ("%h %r, %t, %s, %c").
const DefaultAddressFormat = "%h %r, %t, %s, %c"

// Address format tokens (upstream org.traccar.geocoder.AddressFormat):
//
//	%p postcode   %c country   %s state     %d district
//	%t settlement %u suburb    %r street    %h house
//	%f formatted address
var formatTokens = []string{"%p", "%c", "%s", "%d", "%t", "%u", "%r", "%h", "%f"}

var tokenStrip = func() map[string]*regexp.Regexp {
	m := map[string]*regexp.Regexp{}
	for _, t := range formatTokens {
		m[t] = regexp.MustCompile(`[, ]*` + regexp.QuoteMeta(t))
	}
	return m
}()

var leadingSeparators = regexp.MustCompile(`^[, ]*`)

func (a Address) token(t string) string {
	switch t {
	case "%p":
		return a.Postcode
	case "%c":
		return a.Country
	case "%s":
		return a.State
	case "%d":
		return a.District
	case "%t":
		return a.Settlement
	case "%u":
		return a.Suburb
	case "%r":
		return a.Street
	case "%h":
		return a.House
	case "%f":
		return a.FormattedAddress
	}
	return ""
}

// FormatAddress renders a with an upstream AddressFormat pattern (TC-22-004).
// A missing component removes its token together with the separators
// (", " / " ") in front of it; leading separators are trimmed. Unlike
// upstream, empty strings are treated as missing so providers returning
// "" do not leave dangling commas.
func FormatAddress(format string, a Address) string {
	if format == "" {
		format = DefaultAddressFormat
	}
	out := format
	for _, t := range formatTokens {
		v := strings.TrimSpace(a.token(t))
		if v != "" {
			out = strings.ReplaceAll(out, t, v)
		} else {
			out = tokenStrip[t].ReplaceAllString(out, "")
		}
	}
	out = leadingSeparators.ReplaceAllString(out, "")
	return strings.TrimSpace(out)
}
