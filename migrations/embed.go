// Package migrations embeds the ordered Goose SQL migrations.
//
// Numbering ranges are owned by modules (see docs/CONVENTIONS.md):
// 00001-00099 platform, 00100 identity, 00200 devices, 00300 gateway,
// 00400 positions, 00500 tracking, 00600 history, 00700 trips,
// 00800 geofences, 00900 telemetry, 01000 attributes, 01100 events,
// 01200 calendars, 01300 notifications, 01400 commands, 01500 drivers,
// 01600 maintenance, 01700 orders, 01800 poi, 01900 reports, 02000 location,
// 02100 forwarding, 02200 sharing, 02300 media, 02400 admin,
// 02500 compatibility, 02600 operations, 02700 assistant.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
