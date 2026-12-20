package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

type buyParams struct {
	Item     string `json:"item" neuro:"enum=sword|shield|potion"`
	Quantity int    `json:"quantity" neuro:"min=1,max=10"`
	Coupon   string `json:"coupon,omitempty"`
	Ignored  bool   `json:"-"`
}

func TestDefinition(t *testing.T) {
	s, err := For[buyParams]()
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal([]byte(`{
		"type": "object",
		"properties": {
			"item": {"type":"string","enum":["sword","shield","potion"]},
			"quantity": {"type":"integer","minimum":1,"maximum":10},
			"coupon": {"type":"string"}
		},
		"required": ["item","quantity"]
	}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Definition, want) {
		t.Errorf("got %v, want %v", s.Definition, want)
	}
}

func TestDecode(t *testing.T) {
	s, err := For[buyParams]()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		data string
		want buyParams
	}{
		{"minimum", `{"item":"sword","quantity":1}`, buyParams{Item: "sword", Quantity: 1}},
		{"maximum", `{"item":"potion","quantity":10,"coupon":"sale"}`, buyParams{Item: "potion", Quantity: 10, Coupon: "sale"}},
		{"extra ignored", `{"item":"potion","quantity":1,"price":0}`, buyParams{Item: "potion", Quantity: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.Decode([]byte(tc.data))
			if err != nil || got != tc.want {
				t.Errorf("Decode = (%v, %v), want (%v, nil)", got, err, tc.want)
			}
		})
	}
	for name, data := range map[string]string{
		"missing":    `{"item":"potion"}`,
		"wrong type": `{"item":"potion","quantity":"1"}`,
		"low":        `{"item":"potion","quantity":0}`,
		"high":       `{"item":"potion","quantity":11}`,
		"enum":       `{"item":"boots","quantity":1}`,
		"malformed":  `{`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := s.Decode([]byte(data)); err == nil {
				t.Errorf("accepted %s", data)
			}
		})
	}
}

func TestMissingVsZero(t *testing.T) {
	type params struct {
		X int `json:"x"`
	}
	s, err := For[params]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decode([]byte(`{}`)); err == nil {
		t.Error("accepted missing x")
	}
	if _, err := s.Decode([]byte(`{"x":0}`)); err != nil {
		t.Fatal(err)
	}
}

func TestNoParameters(t *testing.T) {
	s, err := For[struct{}]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decode([]byte(`{}`)); err != nil {
		t.Fatal(err)
	}
}

func TestNestedConstraints(t *testing.T) {
	type params struct {
		Orders []buyParams `json:"orders"`
	}
	s, err := For[params]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decode([]byte(`{"orders":[{"item":"shield","quantity":2}]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decode([]byte(`{"orders":[{"item":"shield","quantity":12}]}`)); err == nil {
		t.Error("accepted invalid nested quantity")
	}
}

func TestInvalidTags(t *testing.T) {
	for _, tag := range []string{"min=bad", "min=3,max=2", "min=1,min=2", "enum=a|b", "typo=1"} {
		t.Run(tag, func(t *testing.T) {
			s := &jsonschema.Schema{Type: "integer"}
			if err := applyTag(s, tag); err == nil {
				t.Errorf("accepted %q", tag)
			}
		})
	}
	_, err := For[struct {
		Item string `json:"item" neuro:"enum=a||b"`
	}]()
	if err == nil || !strings.Contains(err.Error(), "item") {
		t.Errorf("expected a field-specific error, got %v", err)
	}
}
