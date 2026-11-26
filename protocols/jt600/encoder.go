package jt600

// Ported from Traccar v6.17.0 (Apache-2.0) org.traccar.protocol.Jt600ProtocolEncoder@45ae7321.

import (
	"fmt"
	"strconv"
	"time"

	"trackcore/internal/protocol"
	"trackcore/protocols/internal/groupc"
)

// rawOffsetMinutes is TimeZone.getTimeZone(id).getRawOffset() / 60000: the
// standard (non-DST) offset, i.e. the smaller of the January and July
// offsets of the given year.
func rawOffsetMinutes(name string, year int) int {
	loc := groupc.Zone(name)
	_, jan := time.Date(year, 1, 1, 0, 0, 0, 0, loc).Zone()
	_, jul := time.Date(year, 7, 1, 0, 0, 0, 0, loc).Zone()
	off := jan
	if jul < off {
		off = jul
	}
	return off / 60
}

// Encode encodes a command.
func (a *Adapter) Encode(cmd protocol.Command, s *protocol.Session) ([]byte, error) {
	switch cmd.Type {
	case protocol.CommandEngineStop:
		return []byte("(S07,0)"), nil
	case protocol.CommandEngineResume:
		return []byte("(S07,1)"), nil
	case protocol.CommandSetTimezone:
		v, ok := cmd.Attributes[protocol.CommandKeyTimezone]
		if !ok || v == nil {
			// upstream: TimeZone.getTimeZone(null) throws
			return nil, fmt.Errorf("%w: jt600 setTimezone requires timezone", protocol.ErrInvalidFrame)
		}
		year := time.Now().UTC().Year()
		if s != nil {
			year = s.Time().Year()
		}
		return []byte("(S09,1," + strconv.Itoa(rawOffsetMinutes(groupc.JavaString(v), year)) + ")"), nil
	case protocol.CommandRebootDevice:
		return []byte("(S17)"), nil
	}
	return nil, groupc.Unsupported(cmd)
}
