package catalog

import (
	"strings"
	"testing"
)

func TestFlatToolsJSONFormatting(t *testing.T) {
	data := []byte(`[{"type":"function","function":{"name":"T","description":"día","parameters":{"type":"object","properties":{"b":{"type":"string"},"a":{"type":"integer"}},"required":[]}}}]`)
	cat, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := `[{"name": "T", "description": "día", "parameters": {"type": "object", "properties": {"b": {"type": "string"}, "a": {"type": "integer"}}, "required": []}}]`
	if got := cat.FlatToolsJSON(); got != want {
		t.Errorf("FlatToolsJSON() = %s\nwant %s", got, want)
	}
}

func TestFlatToolsJSONPreservesCatalogOrder(t *testing.T) {
	cat, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := cat.FlatToolsJSON()
	prefix := `[{"name": "HassTurnOn", "description": "Enciende o activa un dispositivo, o ABRE cortinas y persianas (domain=cover).", "parameters": {"properties": {"name": {"type": "string"}, "area": {"type": "string"}, "floor": {"type": "string"}, "domain": {"type": "array", "items": {"type": "string"}}, "device_class": {"type": "array", "items": {"type": "string", "enum": ["identify", "restart", "update", "awning", "blind", "curtain", "damper", "door", "garage", "gate", "shade", "shutter", "window", "tv", "speaker", "receiver", "projector", "outlet", "switch", "water", "gas"]}}}, "type": "object", "required": []}}`
	if !strings.HasPrefix(got, prefix) {
		t.Errorf("FlatToolsJSON() prefix mismatch:\n%s", got[:min(len(got), len(prefix)+80)])
	}
	if !strings.Contains(got, `"name": "HassListRemoveItem"`) {
		t.Error("FlatToolsJSON() does not contain the last tool")
	}
	if !strings.Contains(got, "está") || strings.Contains(got, `\u00`) {
		t.Error("FlatToolsJSON() did not keep UTF-8 text unescaped")
	}
	if strings.Contains(got, `\u003c`) || strings.Contains(got, `\u003e`) {
		t.Error("FlatToolsJSON() escaped HTML characters")
	}
}

func TestFlatToolsJSONRejectsInvalid(t *testing.T) {
	if _, err := Parse([]byte(`[]`)); err == nil {
		t.Error("Parse accepted empty catalog")
	}
	if _, err := flattenToolsPrompt([]byte(`[{"type":"function","function":{"description":"x"}}]`)); err == nil {
		t.Error("flattenToolsPrompt accepted tool without name")
	}
}
