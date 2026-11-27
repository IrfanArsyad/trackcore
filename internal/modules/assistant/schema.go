package assistant

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// Tool input schemas are declared once as JSON-Schema maps; the same map is
// sent to the provider and used by validateInput, so the model-facing
// contract and the server-side check cannot drift. Supported subset:
// object (properties, required, additionalProperties:false), string (enum,
// format uuid, maxLength), integer/number (minimum, maximum), boolean,
// array (items, maxItems).

func objSchema(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "maxLength": 200}
}

func enumProp(desc string, vals ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": vals}
}

func uuidProp(desc string) map[string]any {
	return map[string]any{"type": "string", "format": "uuid", "description": desc}
}

func uuidList(desc string, max int) map[string]any {
	return map[string]any{"type": "array", "description": desc, "maxItems": max,
		"items": map[string]any{"type": "string", "format": "uuid"}}
}

func enumList(desc string, max int, vals ...string) map[string]any {
	return map[string]any{"type": "array", "description": desc, "maxItems": max,
		"items": map[string]any{"type": "string", "enum": vals}}
}

func intProp(desc string, min, max int) map[string]any {
	return map[string]any{"type": "integer", "description": desc, "minimum": min, "maximum": max}
}

func numProp(desc string, min, max float64) map[string]any {
	return map[string]any{"type": "number", "description": desc, "minimum": min, "maximum": max}
}

func timeProp(desc string) map[string]any {
	return map[string]any{"type": "string", "maxLength": 40, "description": desc +
		" ISO-8601, e.g. 2026-11-27T08:00:00+07:00. Without an offset the time is in the user's timezone; a bare date means 00:00 of that day."}
}

// validateInput strictly parses raw against schema. It returns the decoded
// object or a list of problems. Invalid JSON is reported separately so the
// caller can answer with {"INVALID_JSON": raw}.
func validateInput(schema map[string]any, raw string) (map[string]any, []string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "{}"
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, nil, false
	}
	if dec.More() {
		return nil, nil, false
	}
	var problems []string
	checkValue(schema, v, "input", &problems)
	if len(problems) > 0 {
		return nil, problems, true
	}
	obj, _ := v.(map[string]any)
	return obj, nil, true
}

func checkValue(s map[string]any, v any, path string, problems *[]string) {
	add := func(format string, a ...any) { *problems = append(*problems, path+": "+fmt.Sprintf(format, a...)) }
	switch s["type"] {
	case "object":
		o, ok := v.(map[string]any)
		if !ok {
			add("must be an object")
			return
		}
		props, _ := s["properties"].(map[string]any)
		keys := make([]string, 0, len(o))
		for k := range o {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ps, ok := props[k].(map[string]any)
			if !ok {
				add("unknown property %q", k)
				continue
			}
			checkValue(ps, o[k], path+"."+k, problems)
		}
		if req, ok := s["required"].([]string); ok {
			for _, k := range req {
				if _, ok := o[k]; !ok {
					add("missing required property %q", k)
				}
			}
		}
	case "string":
		str, ok := v.(string)
		if !ok {
			add("must be a string")
			return
		}
		if max, ok := s["maxLength"].(int); ok && len([]rune(str)) > max {
			add("longer than %d characters", max)
		}
		if enum, ok := s["enum"].([]string); ok {
			found := false
			for _, e := range enum {
				if e == str {
					found = true
				}
			}
			if !found {
				add("must be one of %s", strings.Join(enum, ", "))
			}
		}
		if s["format"] == "uuid" {
			if _, err := uuid.Parse(str); err != nil {
				add("must be a UUID")
			}
		}
	case "integer", "number":
		n, ok := v.(json.Number)
		if !ok {
			add("must be a %s", s["type"])
			return
		}
		f, err := n.Float64()
		if err != nil {
			add("must be a %s", s["type"])
			return
		}
		if s["type"] == "integer" {
			if _, err := n.Int64(); err != nil {
				add("must be an integer")
				return
			}
		}
		if min, ok := toFloat(s["minimum"]); ok && f < min {
			add("must be >= %v", s["minimum"])
		}
		if max, ok := toFloat(s["maximum"]); ok && f > max {
			add("must be <= %v", s["maximum"])
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			add("must be a boolean")
		}
	case "array":
		a, ok := v.([]any)
		if !ok {
			add("must be an array")
			return
		}
		if max, ok := s["maxItems"].(int); ok && len(a) > max {
			add("at most %d items", max)
		}
		items, _ := s["items"].(map[string]any)
		for i, it := range a {
			if items != nil {
				checkValue(items, it, fmt.Sprintf("%s[%d]", path, i), problems)
			}
		}
	}
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

// decodeInto converts the validated object into a typed input struct.
func decodeInto(obj map[string]any, out any) error {
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}
