package catalog

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// ValidationError lists every problem found in a tool call.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string {
	return "invalid tool call: " + strings.Join(e.Problems, "; ")
}

var allowedColors = map[string]bool{
	"red": true, "green": true, "blue": true, "yellow": true,
	"orange": true, "purple": true, "pink": true, "white": true,
	"skyblue": true, "turquoise": true, "magenta": true, "cyan": true,
}

var allowedStates = map[string]bool{
	"on": true, "off": true, "open": true, "closed": true,
}

type slotRange struct {
	tool string
	slot string
}

// Dataset conventions that are stricter than the JSON schema.
var conventionRanges = map[slotRange][2]float64{
	{"HassSetPosition", "position"}:              {0, 100},
	{"HassLightSet", "brightness"}:               {0, 100},
	{"HassLightSet", "temperature"}:              {1000, 10000},
	{"HassFanSetSpeed", "percentage"}:            {0, 100},
	{"HassClimateSetTemperature", "temperature"}: {16, 30},
}

// Validate checks a tool call against the catalog and the dataset conventions.
func (c *Catalog) Validate(call ToolCall) error {
	tool, ok := c.Lookup(call.Name)
	if !ok {
		return &ValidationError{Problems: []string{fmt.Sprintf("unknown tool %q", call.Name)}}
	}

	args := call.Arguments
	if args == nil {
		args = map[string]any{}
	}
	var problems []string

	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		v := args[k]
		prop, ok := tool.Property(k)
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: slot %q is not allowed", tool.Name, k))
			continue
		}
		problems = append(problems, validateValue(tool.Name, prop, v)...)
	}

	for _, r := range tool.Required {
		if _, ok := args[r]; !ok {
			problems = append(problems, fmt.Sprintf("%s: missing required slot %q", tool.Name, r))
		}
	}

	switch tool.Name {
	case "HassLightSet":
		if !hasAny(args, "brightness", "color", "temperature") {
			problems = append(problems, "HassLightSet: needs brightness, color or temperature")
		}
	case "HassStartTimer", "HassIncreaseTimer", "HassDecreaseTimer":
		if !hasPositiveDuration(args) {
			problems = append(problems, fmt.Sprintf("%s: needs a positive hours, minutes or seconds value", tool.Name))
		}
	}

	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

func validateValue(tool string, prop Property, v any) []string {
	var problems []string

	switch prop.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return []string{fmt.Sprintf("%s.%s: expected string", tool, prop.Name)}
		}
		if len(prop.Enum) > 0 && !contains(prop.Enum, s) {
			problems = append(problems, fmt.Sprintf("%s.%s: value %q is not allowed", tool, prop.Name, s))
		}
		if tool == "HassLightSet" && prop.Name == "color" && !allowedColors[s] {
			problems = append(problems, fmt.Sprintf("%s.%s: value %q is not an allowed color", tool, prop.Name, s))
		}
		if tool == "HassGetState" && prop.Name == "state" && !allowedStates[s] {
			problems = append(problems, fmt.Sprintf("%s.%s: value %q is not an allowed state", tool, prop.Name, s))
		}
		return problems

	case "array":
		values, ok := toStringSlice(v)
		if !ok {
			return []string{fmt.Sprintf("%s.%s: expected array of strings", tool, prop.Name)}
		}
		if len(values) == 0 {
			return []string{fmt.Sprintf("%s.%s: array must not be empty", tool, prop.Name)}
		}
		for _, s := range values {
			if len(prop.ItemEnum) > 0 && !contains(prop.ItemEnum, s) {
				problems = append(problems, fmt.Sprintf("%s.%s: value %q is not allowed", tool, prop.Name, s))
			}
		}
		return problems

	case "integer":
		f, ok := toFloat(v)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
			return []string{fmt.Sprintf("%s.%s: expected integer", tool, prop.Name)}
		}
		return validateNumber(tool, prop, f)

	case "number":
		f, ok := toFloat(v)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return []string{fmt.Sprintf("%s.%s: expected number", tool, prop.Name)}
		}
		return validateNumber(tool, prop, f)

	default:
		return []string{fmt.Sprintf("%s.%s: unsupported schema type %q", tool, prop.Name, prop.Type)}
	}
}

func validateNumber(tool string, prop Property, f float64) []string {
	var problems []string
	lo, hi := prop.Minimum, prop.Maximum
	if r, ok := conventionRanges[slotRange{tool, prop.Name}]; ok {
		l, h := r[0], r[1]
		lo, hi = &l, &h
	}
	if lo != nil && f < *lo {
		problems = append(problems, fmt.Sprintf("%s.%s=%v is below minimum %v", tool, prop.Name, f, *lo))
	}
	if hi != nil && f > *hi {
		problems = append(problems, fmt.Sprintf("%s.%s=%v is above maximum %v", tool, prop.Name, f, *hi))
	}
	if isDurationSlot(prop.Name) && f < 0 {
		problems = append(problems, fmt.Sprintf("%s.%s=%v must not be negative", tool, prop.Name, f))
	}
	return problems
}

func isDurationSlot(slot string) bool {
	switch slot {
	case "hours", "minutes", "seconds",
		"start_hours", "start_minutes", "start_seconds":
		return true
	}
	return false
}

func hasAny(args map[string]any, names ...string) bool {
	for _, name := range names {
		if _, ok := args[name]; ok {
			return true
		}
	}
	return false
}

func hasPositiveDuration(args map[string]any) bool {
	for _, slot := range []string{"hours", "minutes", "seconds"} {
		v, ok := args[slot]
		if !ok {
			continue
		}
		if f, ok := toFloat(v); ok && f > 0 {
			return true
		}
	}
	return false
}

func toStringSlice(v any) ([]string, bool) {
	switch a := v.(type) {
	case []string:
		return a, true
	case []any:
		out := make([]string, 0, len(a))
		for _, item := range a {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float32:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func contains(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}
