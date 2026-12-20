// Package schema infers and validates Neuro action parameters.
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Schema pairs the definition sent to Neuro with its local validator.
// Treat Definition as read-only after construction.
type Schema[T any] struct {
	Definition map[string]any
	resolved   *jsonschema.Resolved
}

// For builds a schema once per action. Fields are required unless marked
// omitempty or omitzero. Use neuro:"min=1,max=10" on numbers and
// neuro:"enum=sword|shield|potion" on strings.
func For[T any]() (*Schema[T], error) {
	t := reflect.TypeFor[T]()
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("action parameters must be a struct, got %v", t)
	}
	s, err := jsonschema.For[T](nil)
	if err != nil {
		return nil, err
	}
	if s.Type != "object" {
		return nil, fmt.Errorf("action parameters must encode as an object, got %v", t)
	}
	if err := configure(t, s); err != nil {
		return nil, err
	}
	simplify(s)
	resolved, err := s.Resolve(nil)
	if err != nil {
		return nil, err
	}

	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var definition map[string]any
	if err := json.Unmarshal(raw, &definition); err != nil {
		return nil, err
	}
	return &Schema[T]{Definition: definition, resolved: resolved}, nil
}

// Decode takes the unwrapped JSON from parseActionData. Validate the original
// object first: decoding straight into T would hide missing required fields.
func (s *Schema[T]) Decode(data json.RawMessage) (T, error) {
	var params T
	var input any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&input); err != nil {
		return params, err
	}
	if err := s.resolved.Validate(input); err != nil {
		return params, err
	}
	if err := json.Unmarshal(data, &params); err != nil {
		return params, err
	}
	return params, nil
}

// Walk the inferred properties, including fields inside arrays of structs.
func configure(t reflect.Type, s *jsonschema.Schema) error {
	// Google infers nullable types for pointers and slices. Neuro uses a
	// single type per property; optional values can be omitted instead.
	if len(s.Types) == 2 && s.Types[0] == "null" {
		s.Type, s.Types = s.Types[1], nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch s.Type {
	case "array":
		if t.Kind() != reflect.Slice && t.Kind() != reflect.Array {
			return fmt.Errorf("unexpected array schema for %v; check for duplicate JSON names", t)
		}
		return configure(t.Elem(), s.Items)
	case "object":
		if t.Kind() != reflect.Struct {
			return fmt.Errorf("expected a struct with named properties, got %v", t)
		}
	case "":
		return fmt.Errorf("expected a concrete parameter type, got %v", t)
	default:
		return nil
	}

	for _, field := range reflect.VisibleFields(t) {
		if !field.IsExported() || field.Anonymous {
			continue
		}
		name, options, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		if slices.Contains(strings.Split(options, ","), "string") {
			return fmt.Errorf("%s: json string encoding is not supported", name)
		}
		property := s.Properties[name]
		if property == nil {
			return fmt.Errorf("no inferred property for %s", field.Name)
		}
		if err := configure(field.Type, property); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if tag, ok := field.Tag.Lookup("neuro"); ok {
			if err := applyTag(property, tag); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	return nil
}

// Neuro has limited support for additionalProperties and description.
func simplify(s *jsonschema.Schema) {
	s.AdditionalProperties = nil
	s.Description = ""
	for _, prop := range s.Properties {
		simplify(prop)
	}
	if s.Items != nil {
		simplify(s.Items)
	}
}
