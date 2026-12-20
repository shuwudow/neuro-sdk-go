package schema

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

func applyTag(s *jsonschema.Schema, tag string) error {
	seen := make(map[string]bool)
	for option := range strings.SplitSeq(tag, ",") {
		key, value, ok := strings.Cut(option, "=")
		if !ok || value == "" || seen[key] {
			return fmt.Errorf("invalid or repeated neuro option %q", option)
		}
		seen[key] = true

		switch key {
		case "enum":
			if s.Type != "string" {
				return fmt.Errorf("enum requires a string field")
			}
			for item := range strings.SplitSeq(value, "|") {
				if item == "" || slices.Contains(s.Enum, any(item)) {
					return fmt.Errorf("empty or duplicate enum value %q", item)
				}
				s.Enum = append(s.Enum, item)
			}
		case "min", "max":
			if s.Type != "integer" && s.Type != "number" {
				return fmt.Errorf("%s requires a numeric field", key)
			}
			n, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return fmt.Errorf("invalid %s value %q", key, value)
			}
			if s.Type == "integer" && n != math.Trunc(n) {
				return fmt.Errorf("%s must be an integer", key)
			}
			// Don't widen inferred limits, e.g. 0..255 for a uint8.
			if (s.Minimum != nil && n < *s.Minimum) || (s.Maximum != nil && n > *s.Maximum) {
				return fmt.Errorf("%s conflicts with the field's numeric bounds", option)
			}
			if key == "min" {
				s.Minimum = &n
			} else {
				s.Maximum = &n
			}
		default:
			return fmt.Errorf("unknown neuro option %q", key)
		}
	}
	return nil
}
