package catalog

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestLoadCatalogMatchesDataset(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Hash() != ExpectedSHA256 {
		t.Errorf("hash = %s, want %s", c.Hash(), ExpectedSHA256)
	}
	if len(c.Tools()) != 25 {
		t.Fatalf("tool count = %d, want 25", len(c.Tools()))
	}

	wantNames := []string{
		"HassTurnOn", "HassTurnOff", "HassGetState", "HassSetPosition",
		"HassLightSet", "HassFanSetSpeed", "HassClimateSetTemperature",
		"HassClimateGetTemperature", "HassClimateSetFanMode",
		"HassGetCurrentDate", "HassGetCurrentTime", "HassGetWeather",
		"HassStartTimer", "HassCancelTimer", "HassCancelAllTimers",
		"HassIncreaseTimer", "HassDecreaseTimer", "HassPauseTimer",
		"HassUnpauseTimer", "HassTimerStatus",
		"HassShoppingListAddItem", "HassShoppingListCompleteItem",
		"HassListAddItem", "HassListCompleteItem", "HassListRemoveItem",
	}
	gotNames := make([]string, 0, len(c.Tools()))
	for _, tool := range c.Tools() {
		gotNames = append(gotNames, tool.Name)
	}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Errorf("tool names/order = %v, want %v", gotNames, wantNames)
	}

	if _, ok := c.Lookup("HassTurnOn"); !ok {
		t.Error("HassTurnOn not found")
	}
	if _, ok := c.Lookup("HassDoesNotExist"); ok {
		t.Error("unexpected tool found")
	}
}

func TestCatalogSchemaDetails(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	tool, ok := c.Lookup("HassSetPosition")
	if !ok {
		t.Fatal("HassSetPosition not found")
	}
	pos, ok := tool.Property("position")
	if !ok {
		t.Fatal("position slot not found")
	}
	if pos.Type != "integer" || pos.Minimum == nil || *pos.Minimum != 0 || pos.Maximum == nil || *pos.Maximum != 100 {
		t.Errorf("position schema = %+v", pos)
	}
	if !tool.HasRequired("position") {
		t.Error("position should be required")
	}

	tool, _ = c.Lookup("HassFanSetSpeed")
	domain, ok := tool.Property("domain")
	if !ok || domain.Type != "array" || domain.ItemType != "string" {
		t.Errorf("HassFanSetSpeed domain schema = %+v, ok=%v", domain, ok)
	}

	raw := c.Raw()
	if len(raw) == 0 {
		t.Error("Raw returned no data")
	}
	var decoded []any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Errorf("Raw is not valid JSON: %v", err)
	}
}

func TestValidateAcceptsValidCalls(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	calls := []ToolCall{
		{Name: "HassTurnOn", Arguments: map[string]any{"area": "Sala", "domain": []string{"light"}}},
		{Name: "HassTurnOff", Arguments: map[string]any{"name": "Luz principal", "domain": []any{"light"}}},
		{Name: "HassGetState", Arguments: map[string]any{"name": "Luz", "domain": []string{"light"}, "state": "on"}},
		{Name: "HassSetPosition", Arguments: map[string]any{"name": "Cortina", "position": float64(50)}},
		{Name: "HassLightSet", Arguments: map[string]any{"name": "Luz", "brightness": 50}},
		{Name: "HassLightSet", Arguments: map[string]any{"name": "Luz", "color": "skyblue"}},
		{Name: "HassLightSet", Arguments: map[string]any{"name": "Luz", "temperature": 2700}},
		{Name: "HassFanSetSpeed", Arguments: map[string]any{"name": "Ventilador", "percentage": 33}},
		{Name: "HassClimateSetTemperature", Arguments: map[string]any{"name": "Aire", "temperature": 22.0}},
		{Name: "HassClimateGetTemperature", Arguments: map[string]any{"area": "Sala"}},
		{Name: "HassClimateSetFanMode", Arguments: map[string]any{"name": "Aire", "fan_mode": "low"}},
		{Name: "HassGetCurrentDate", Arguments: map[string]any{}},
		{Name: "HassGetCurrentTime"},
		{Name: "HassGetWeather", Arguments: map[string]any{"name": "Clima"}},
		{Name: "HassStartTimer", Arguments: map[string]any{"minutes": 30}},
		{Name: "HassCancelTimer", Arguments: map[string]any{}},
		{Name: "HassCancelTimer", Arguments: map[string]any{"name": "pasta"}},
		{Name: "HassCancelAllTimers", Arguments: map[string]any{"area": "Cocina"}},
		{Name: "HassIncreaseTimer", Arguments: map[string]any{"minutes": 5, "name": "pasta"}},
		{Name: "HassDecreaseTimer", Arguments: map[string]any{"seconds": 30}},
		{Name: "HassPauseTimer", Arguments: map[string]any{"start_minutes": 10}},
		{Name: "HassUnpauseTimer", Arguments: map[string]any{}},
		{Name: "HassTimerStatus", Arguments: map[string]any{"name": "pasta"}},
		{Name: "HassShoppingListAddItem", Arguments: map[string]any{"item": "leche"}},
		{Name: "HassShoppingListCompleteItem", Arguments: map[string]any{"item": "leche"}},
		{Name: "HassListAddItem", Arguments: map[string]any{"name": "Tareas", "item": "sacar la basura"}},
		{Name: "HassListCompleteItem", Arguments: map[string]any{"name": "Tareas", "item": "sacar la basura"}},
		{Name: "HassListRemoveItem", Arguments: map[string]any{"name": "Tareas", "item": "sacar la basura"}},
	}
	for _, call := range calls {
		if err := c.Validate(call); err != nil {
			t.Errorf("Validate(%s %v): %v", call.Name, call.Arguments, err)
		}
	}
}

func TestValidateRejectsInvalidCalls(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	cases := []struct {
		name string
		call ToolCall
	}{
		{"unknown tool", ToolCall{Name: "HassDoesNotExist"}},
		{"unknown slot", ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"color": "red"}}},
		{"missing required", ToolCall{Name: "HassSetPosition", Arguments: map[string]any{"name": "Cortina"}}},
		{"missing list name", ToolCall{Name: "HassListAddItem", Arguments: map[string]any{"item": "leche"}}},
		{"missing fan_mode", ToolCall{Name: "HassClimateSetFanMode"}},
		{"wrong string type", ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"name": 3}}},
		{"wrong array type", ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"domain": "light"}}},
		{"empty array", ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"domain": []string{}}}},
		{"array item type", ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"domain": []any{"light", 2}}}},
		{"fractional integer", ToolCall{Name: "HassLightSet", Arguments: map[string]any{"brightness": 50.5}}},
		{"bool integer", ToolCall{Name: "HassLightSet", Arguments: map[string]any{"brightness": true}}},
		{"brightness range", ToolCall{Name: "HassLightSet", Arguments: map[string]any{"brightness": 101}}},
		{"position range", ToolCall{Name: "HassSetPosition", Arguments: map[string]any{"position": -1}}},
		{"percentage range", ToolCall{Name: "HassFanSetSpeed", Arguments: map[string]any{"percentage": 101}}},
		{"light temperature range", ToolCall{Name: "HassLightSet", Arguments: map[string]any{"temperature": 500}}},
		{"climate temperature range", ToolCall{Name: "HassClimateSetTemperature", Arguments: map[string]any{"temperature": 31}}},
		{"color list", ToolCall{Name: "HassLightSet", Arguments: map[string]any{"color": "lila"}}},
		{"state list", ToolCall{Name: "HassGetState", Arguments: map[string]any{"state": "encendida"}}},
		{"device class enum", ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"device_class": []string{"teapot"}}}},
		{"light set without value", ToolCall{Name: "HassLightSet", Arguments: map[string]any{"name": "Luz"}}},
		{"start timer without duration", ToolCall{Name: "HassStartTimer", Arguments: map[string]any{"name": "pasta"}}},
		{"start timer zero duration", ToolCall{Name: "HassStartTimer", Arguments: map[string]any{"minutes": 0}}},
		{"increase timer without duration", ToolCall{Name: "HassIncreaseTimer", Arguments: map[string]any{"name": "pasta"}}},
		{"decrease timer without duration", ToolCall{Name: "HassDecreaseTimer", Arguments: map[string]any{"name": "pasta"}}},
		{"negative duration", ToolCall{Name: "HassCancelTimer", Arguments: map[string]any{"start_minutes": -1}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := c.Validate(tc.call)
			if err == nil {
				t.Fatalf("Validate(%+v) succeeded, want error", tc.call)
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Errorf("error type = %T, want *ValidationError", err)
			}
		})
	}
}
