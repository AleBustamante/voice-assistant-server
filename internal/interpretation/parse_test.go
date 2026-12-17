package interpretation

import (
	"reflect"
	"testing"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
)

func TestParseCompletionText(t *testing.T) {
	res, err := ParseCompletion("No encuentro «horno» en tu casa.<|im_end|>")
	if err != nil {
		t.Fatalf("ParseCompletion: %v", err)
	}
	if res.Kind != ParseText || res.Text != "No encuentro «horno» en tu casa." {
		t.Errorf("result = %+v", res)
	}
}

func TestParseCompletionToolCalls(t *testing.T) {
	raw := `<|tool_call_start|>[HassTurnOff(area="Sala", domain=["light"]), HassClimateSetTemperature(temperature=21.5, area='Cocina'), HassGetState(on=True, state=None, extra={"a": [1, -2]})]<|tool_call_end|><|im_end|>`
	res, err := ParseCompletion(raw)
	if err != nil {
		t.Fatalf("ParseCompletion: %v", err)
	}
	if res.Kind != ParseToolCalls || len(res.Calls) != 3 {
		t.Fatalf("result = %+v", res)
	}
	want := []catalog.ToolCall{
		{Name: "HassTurnOff", Arguments: map[string]any{"area": "Sala", "domain": []any{"light"}}},
		{Name: "HassClimateSetTemperature", Arguments: map[string]any{"temperature": 21.5, "area": "Cocina"}},
		{Name: "HassGetState", Arguments: map[string]any{"on": true, "state": nil, "extra": map[string]any{"a": []any{1, -2}}}},
	}
	if !reflect.DeepEqual(res.Calls, want) {
		t.Errorf("calls = %#v\nwant %#v", res.Calls, want)
	}
}

func TestParseCompletionRejectsMalformed(t *testing.T) {
	tests := []string{
		"",
		"<|im_end|>",
		`<|tool_call_start|>[HassTurnOn(area="Sala")]<|im_end|>`,
		`<|tool_call_start|>[HassTurnOn(area="Sala")]`,
		`<|tool_call_start|>[]<|tool_call_end|>`,
		`<|tool_call_start|>[HassTurnOn("Sala")]<|tool_call_end|>`,
		`<|tool_call_start|>[HassTurnOn(area=foo)]<|tool_call_end|>`,
		`<|tool_call_start|>[HassTurnOn(area="Sala",)]<|tool_call_end|>`,
		`<|tool_call_start|>[HassTurnOn(area="Sala")]<|tool_call_end|> extra`,
		`texto <|tool_call_start|>[HassTurnOn()]<|tool_call_end|>`,
		`<|tool_call_start|>[HassTurnOn(area="Sala") <|tool_call_end|>`,
		`<|tool_call_start|>[HassTurnOn(a=1, a=2)]<|tool_call_end|>`,
		`<|tool_call_end|>texto`,
	}
	for _, raw := range tests {
		if res, err := ParseCompletion(raw); err == nil {
			t.Errorf("ParseCompletion(%q) succeeded with %+v, want error", raw, res)
		}
	}
}
