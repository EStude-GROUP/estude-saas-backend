package ai

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
)

// ValidateShape enforces the deliberately small JSON Schema subset emitted by
// our adapters, including required nullable fields. Domain validators then check
// grounding, reference integrity, bounds and answer semantics.
func ValidateShape(raw []byte, schema any) error {
	if len(raw) > 2<<20 {
		return ErrOutput
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if dec.Decode(&value) != nil {
		return ErrOutput
	}
	encoded, e := json.Marshal(schema)
	if e != nil {
		return ErrOutput
	}
	var spec map[string]any
	if json.Unmarshal(encoded, &spec) != nil {
		return ErrOutput
	}
	if !shape(value, spec, 0) {
		return ErrOutput
	}
	return nil
}
func shape(value any, spec map[string]any, depth int) bool {
	if depth > 32 {
		return false
	}
	kind := ""
	switch value.(type) {
	case nil:
		kind = "null"
	case map[string]any:
		kind = "object"
	case []any:
		kind = "array"
	case string:
		kind = "string"
	case bool:
		kind = "boolean"
	case json.Number:
		kind = "number"
	default:
		return false
	}
	types := []string{}
	switch t := spec["type"].(type) {
	case string:
		types = []string{t}
	case []any:
		for _, v := range t {
			s, ok := v.(string)
			if !ok {
				return false
			}
			types = append(types, s)
		}
	default:
		return false
	}
	match := false
	for _, t := range types {
		if t == kind {
			match = true
		}
		if t == "integer" && kind == "number" {
			n, e := strconv.ParseFloat(string(value.(json.Number)), 64)
			match = e == nil && !math.IsInf(n, 0) && math.Trunc(n) == n
		}
	}
	if !match {
		return false
	}
	if kind == "null" {
		return true
	}
	switch v := value.(type) {
	case map[string]any:
		properties, _ := spec["properties"].(map[string]any)
		required, _ := spec["required"].([]any)
		for _, r := range required {
			key, ok := r.(string)
			if !ok {
				return false
			}
			if _, ok = v[key]; !ok {
				return false
			}
		}
		for key, item := range v {
			child, exists := properties[key]
			if !exists {
				if spec["additionalProperties"] == false {
					return false
				}
				continue
			}
			sub, ok := child.(map[string]any)
			if !ok || !shape(item, sub, depth+1) {
				return false
			}
		}
	case []any:
		if n, ok := spec["minItems"].(float64); ok && len(v) < int(n) {
			return false
		}
		if n, ok := spec["maxItems"].(float64); ok && len(v) > int(n) {
			return false
		}
		item, ok := spec["items"].(map[string]any)
		if !ok {
			return false
		}
		for _, entry := range v {
			if !shape(entry, item, depth+1) {
				return false
			}
		}
	}
	return true
}
