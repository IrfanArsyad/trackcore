// Package protocoltest is the golden fixture runner (TC-04-008), fuzz
// harness (TC-04-009) and upstream differential harness (TC-04-010) for
// protocol adapters.
//
// A fixture file (tests/fixtures/protocols/<protocol>/*.json) describes one
// ordered scenario sharing a single protocol.Session, mirroring one upstream
// JUnit test method in which a decoder instance (and its device session) is
// reused across verifyDecode calls:
//
//	{
//	  "protocol": "gt06",
//	  "transport": "tcp",
//	  "provenance": {"kind": "upstream-test", "source": "src/test/java/.../Gt06ProtocolDecoderTest.java",
//	                 "method": "testDecode", "upstream": "traccar v6.17.0", "commit": "45ae73...", "license": "Apache-2.0"},
//	  "session": {"uniqueId": "", "model": "", "options": {}},
//	  "frameCheck": true,
//	  "steps": [
//	    {"line": 17, "input": "78780d01...0d0a", "expect": {"positions": []}},
//	    {"line": 21, "input": "7979...", "expect": {"positions": [
//	        {"checks": "attributes", "attributes": {"temp1": 25.5}, "attributeTypes": {"temp1": "double"}}]}}
//	  ]
//	}
//
// Step modes:
//   - "decode" (default): Decode(input) directly (upstream ProtocolDecoder tests).
//   - "stream": feed input (or chunks, in order) through Frame like the
//     gateway, decoding every complete frame; results are aggregated.
//   - "frame": run Frame over input; expect.frames lists the frames (hex).
//   - "encode": Encode(command); expect.output (hex) or expect.outputText.
//   - "http": build an HTTP request and call DecodeHTTP/RespondHTTP.
//
// Identity follows the gateway: a Result.Identify marks the session
// identified (session.uniqueId); positions are counted only when the session
// is identified or the position carries its own uniqueId, exactly like the
// upstream test harness whose device session only exists after a message
// provided a unique ID. protocol.ErrNotIdentified from Decode counts as "no
// positions" unless the step expects error "notidentified".
//
// Expected positions always assert the decoded count (like upstream
// verifyDecode). "checks" selects upstream ProtocolTest.Checks: "all"
// (default; range sanity of time, coordinates, speed, course, altitude and
// attribute types), "attributes" (attribute type checks, non-empty
// attributes) or "none". Speeds are compared in m/s ("speed") or in knots
// ("speedKnots", as written in upstream tests).
package protocoltest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Kinds of provenance.
const (
	KindUpstreamTest = "upstream-test" // extracted verbatim from a pinned upstream *Test.java
	KindDerived      = "derived"       // built from upstream decoder source/vectors (documented in notes)
	KindSynthetic    = "synthetic"     // TrackCore-authored malformed/fragmented/edge cases
)

// File is one fixture scenario.
type File struct {
	Protocol    string     `json:"protocol"`
	Description string     `json:"description,omitempty"`
	Transport   string     `json:"transport,omitempty"`
	Provenance  Provenance `json:"provenance"`
	Session     Preset     `json:"session"`
	// FrameCheck asserts, for decode steps of stream adapters, that
	// Frame(input) consumes exactly the whole input (frame/decoder parity).
	FrameCheck bool   `json:"frameCheck,omitempty"`
	Steps      []Step `json:"steps"`

	path string
}

// Path returns the file the fixture was loaded from.
func (f *File) Path() string { return f.path }

// Provenance records where a fixture comes from.
type Provenance struct {
	Kind     string `json:"kind"`
	Source   string `json:"source,omitempty"`
	Method   string `json:"method,omitempty"`
	Upstream string `json:"upstream,omitempty"`
	Commit   string `json:"commit,omitempty"`
	License  string `json:"license,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

// Preset configures the session (initially or before a step).
type Preset struct {
	UniqueID string            `json:"uniqueId,omitempty"`
	Model    *string           `json:"model,omitempty"`
	Options  map[string]string `json:"options,omitempty"`
	Values   map[string]any    `json:"values,omitempty"`
}

// Step is one stimulus with expectations.
type Step struct {
	Name    string       `json:"name,omitempty"`
	Line    int          `json:"line,omitempty"`
	Mode    string       `json:"mode,omitempty"`
	Session *Preset      `json:"session,omitempty"`
	Input   string       `json:"input,omitempty"`   // hex
	Text    string       `json:"text,omitempty"`    // ISO-8859-1 text input (alternative to input)
	Chunks  []string     `json:"chunks,omitempty"`  // stream mode: hex chunks in order
	HTTP    *HTTPRequest `json:"http,omitempty"`    // http mode
	Command *Command     `json:"command,omitempty"` // encode mode
	// FrameCheck overrides File.FrameCheck for this step.
	FrameCheck *bool  `json:"frameCheck,omitempty"`
	Expect     Expect `json:"expect"`
	// Skip documents a known, reviewed difference; the step is reported as skipped.
	Skip string `json:"skip,omitempty"`
}

// HTTPRequest is an HTTP stimulus.
type HTTPRequest struct {
	Method  string            `json:"method,omitempty"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
	BodyHex string            `json:"bodyHex,omitempty"`
	Remote  string            `json:"remote,omitempty"`
}

// Command is an encode stimulus.
type Command struct {
	Type        string         `json:"type"`
	Attributes  map[string]any `json:"attributes,omitempty"`
	TextChannel bool           `json:"textChannel,omitempty"`
}

// Expect lists assertions; nil/omitted fields are not checked except
// Positions, whose count is always asserted for decode/stream/http steps.
type Expect struct {
	// Error: "" (success), "invalid", "checksum", "toolarge", "needmore",
	// "unsupported", "notidentified" or "any".
	Error          string           `json:"error,omitempty"`
	Positions      []PositionExpect `json:"positions,omitempty"` // omitted = expect none
	Responses      *[]string        `json:"responses,omitempty"` // hex, in order
	ResponseTexts  *[]string        `json:"responseTexts,omitempty"`
	Identify       *string          `json:"identify,omitempty"`
	CommandResults *[]CommandResult `json:"commandResults,omitempty"`
	MediaCount     *int             `json:"mediaCount,omitempty"`
	Close          *bool            `json:"close,omitempty"`
	AckPolicy      *string          `json:"ackPolicy,omitempty"` // afterCommit|immediate|none
	Frames         *[]string        `json:"frames,omitempty"`    // frame mode
	Remainder      *string          `json:"remainder,omitempty"` // frame/stream mode: unconsumed hex
	Output         *string          `json:"output,omitempty"`    // encode mode hex
	OutputText     *string          `json:"outputText,omitempty"`
	HTTPStatus     int              `json:"httpStatus,omitempty"`
	HTTPBody       *string          `json:"httpBody,omitempty"`
}

// CommandResult expectation.
type CommandResult struct {
	Result      string `json:"result"`
	Correlation string `json:"correlation,omitempty"`
	UniqueID    string `json:"uniqueId,omitempty"`
}

// PositionExpect asserts one decoded position.
type PositionExpect struct {
	Checks     string   `json:"checks,omitempty"` // all|attributes|none
	UniqueID   *string  `json:"uniqueId,omitempty"`
	FixTime    *string  `json:"fixTime,omitempty"`
	DeviceTime *string  `json:"deviceTime,omitempty"`
	Valid      *bool    `json:"valid,omitempty"`
	Outdated   *bool    `json:"outdated,omitempty"`
	Latitude   *float64 `json:"latitude,omitempty"`
	Longitude  *float64 `json:"longitude,omitempty"`
	Altitude   *float64 `json:"altitude,omitempty"`
	Speed      *float64 `json:"speed,omitempty"`      // m/s
	SpeedKnots *float64 `json:"speedKnots,omitempty"` // upstream unit
	Course     *float64 `json:"course,omitempty"`
	Accuracy   *float64 `json:"accuracy,omitempty"`
	// Attributes compares listed keys; a JSON null asserts absence.
	Attributes map[string]any `json:"attributes,omitempty"`
	// AttributeTypes optionally pins the value class: integer|long|double|
	// float|string|boolean (upstream assertEquals distinguishes Long/Double).
	AttributeTypes map[string]string `json:"attributeTypes,omitempty"`
	Network        *NetworkExpect    `json:"network,omitempty"`
	// Tolerance for float comparisons (default 1e-5 like upstream).
	Tolerance float64 `json:"tolerance,omitempty"`
}

// NetworkExpect asserts LBS data.
type NetworkExpect struct {
	Cells []CellExpect `json:"cells,omitempty"`
	Wifi  []WifiExpect `json:"wifi,omitempty"`
}

// CellExpect asserts one cell tower.
type CellExpect struct {
	MCC    *int   `json:"mcc,omitempty"`
	MNC    *int   `json:"mnc,omitempty"`
	LAC    *int64 `json:"lac,omitempty"`
	CID    *int64 `json:"cid,omitempty"`
	Signal *int   `json:"signal,omitempty"`
}

// WifiExpect asserts one access point.
type WifiExpect struct {
	MAC    *string `json:"mac,omitempty"`
	Signal *int    `json:"signal,omitempty"`
}

// MaxFixtureBytes bounds a fixture file.
const MaxFixtureBytes = 8 << 20

// Load reads every *.json fixture under dir (recursively), sorted by path.
func Load(dir string) ([]*File, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".json") {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	out := make([]*File, 0, len(paths))
	for _, p := range paths {
		f, err := LoadFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// LoadFile parses one fixture file strictly.
func LoadFile(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxFixtureBytes {
		return nil, fmt.Errorf("%s: fixture exceeds %d bytes", path, MaxFixtureBytes)
	}
	f, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f.path = path
	return f, nil
}

// Parse decodes and validates a fixture.
func Parse(b []byte) (*File, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	return &f, nil
}

// Validate checks structural rules (provenance, modes, inputs).
func (f *File) Validate() error {
	if f.Protocol == "" {
		return fmt.Errorf("protocol required")
	}
	switch f.Provenance.Kind {
	case KindUpstreamTest:
		if f.Provenance.Source == "" || f.Provenance.Commit == "" || f.Provenance.License == "" {
			return fmt.Errorf("upstream-test provenance requires source, commit and license")
		}
	case KindDerived, KindSynthetic:
		if f.Provenance.Notes == "" && f.Provenance.Source == "" {
			return fmt.Errorf("%s provenance requires notes or source", f.Provenance.Kind)
		}
	default:
		return fmt.Errorf("provenance.kind must be %s|%s|%s", KindUpstreamTest, KindDerived, KindSynthetic)
	}
	if len(f.Steps) == 0 {
		return fmt.Errorf("at least one step required")
	}
	for i, s := range f.Steps {
		switch s.mode() {
		case "decode", "stream", "frame":
			if s.Input == "" && s.Text == "" && len(s.Chunks) == 0 {
				return fmt.Errorf("step %d: input, text or chunks required", i)
			}
		case "encode":
			if s.Command == nil || s.Command.Type == "" {
				return fmt.Errorf("step %d: command.type required", i)
			}
		case "http":
			if s.HTTP == nil || s.HTTP.URL == "" {
				return fmt.Errorf("step %d: http.url required", i)
			}
		default:
			return fmt.Errorf("step %d: unknown mode %q", i, s.Mode)
		}
		switch s.Expect.Error {
		case "", "invalid", "checksum", "toolarge", "needmore", "unsupported", "notidentified", "any":
		default:
			return fmt.Errorf("step %d: unknown expected error %q", i, s.Expect.Error)
		}
		for j, p := range s.Expect.Positions {
			switch p.Checks {
			case "", "all", "attributes", "none":
			default:
				return fmt.Errorf("step %d position %d: unknown checks %q", i, j, p.Checks)
			}
		}
	}
	return nil
}

func (s Step) mode() string {
	if s.Mode == "" {
		if s.HTTP != nil {
			return "http"
		}
		if s.Command != nil {
			return "encode"
		}
		return "decode"
	}
	return s.Mode
}

// Encode renders a fixture as indented JSON (generator output).
func Encode(f *File) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
