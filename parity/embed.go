// Package parity embeds the pinned upstream inventory (TC-00-001/002) and
// the feature/protocol parity matrices so the running server can report
// evidence status (admin parity view) and tests can assert coverage.
package parity

import "embed"

//go:embed upstream/*.csv upstream/PIN.txt *.csv
var FS embed.FS
