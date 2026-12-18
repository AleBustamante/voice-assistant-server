package demolog

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

func TestFormatActionsSpanish(t *testing.T) {
	entities := []home.Entity{
		{ID: "light.sala", Domain: "light", FriendlyName: "Luz de la sala", Area: "Sala"},
		{ID: "cover.sala", Domain: "cover", FriendlyName: "Cortina de la sala", Area: "Sala"},
	}
	tests := []struct {
		call catalog.ToolCall
		want string
	}{
		{catalog.ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz de la sala"}}, "encender Luz de la sala"},
		{catalog.ToolCall{Name: "HassTurnOff", Arguments: map[string]any{"name": "luz de la sala"}}, "apagar Luz de la sala"},
		{catalog.ToolCall{Name: "HassLightSet", Arguments: map[string]any{"name": "Luz de la sala", "brightness": 50}}, "ajustar el brillo de Luz de la sala al 50%"},
		{catalog.ToolCall{Name: "HassLightSet", Arguments: map[string]any{"name": "Luz de la sala", "color": "red"}}, "cambiar el color de Luz de la sala a red"},
		{catalog.ToolCall{Name: "HassSetPosition", Arguments: map[string]any{"name": "Cortina de la sala", "position": 100}}, "abrir Cortina de la sala"},
		{catalog.ToolCall{Name: "HassSetPosition", Arguments: map[string]any{"name": "Cortina de la sala", "position": 0}}, "cerrar Cortina de la sala"},
		{catalog.ToolCall{Name: "HassClimateSetTemperature", Arguments: map[string]any{"name": "Aire acondicionado de la sala", "temperature": 22}}, "ajustar la temperatura de Aire acondicionado de la sala a 22 °C"},
		{catalog.ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"area": "Sala", "domain": []any{"light"}}}, "encender las luces de Sala"},
	}
	for _, tc := range tests {
		got := FormatActions([]catalog.ToolCall{tc.call}, entities)
		if got != tc.want {
			t.Errorf("FormatActions(%s) = %q, want %q", tc.call.Name, got, tc.want)
		}
	}
}

func TestFormatActionsUnknownToolHasNoInternalName(t *testing.T) {
	got := FormatActions([]catalog.ToolCall{{Name: "HassFutureThing", Arguments: map[string]any{"secret": "x"}}}, nil)
	if strings.Contains(got, "HassFutureThing") || strings.Contains(got, "{") {
		t.Errorf("fallback leaked tool details: %q", got)
	}
}

func TestPresenterNeverPrintsTranscriptOrResponseText(t *testing.T) {
	var buf bytes.Buffer
	p := NewPresenter(&buf)
	p.Observe(Event{Kind: KindInterpret, Satellite: "salon", Duration: 2 * time.Second, Cache: "hit", Negative: true, Entities: 4})
	p.Observe(Event{Kind: KindTotal, Satellite: "salon", Duration: 3 * time.Second})
	out := buf.String()
	if !strings.Contains(out, "respuesta breve sin acción") || !strings.Contains(out, "caché reutilizada") {
		t.Errorf("unexpected presenter output:\n%s", out)
	}
	if !strings.Contains(out, "[demo]") {
		t.Errorf("missing prefix:\n%s", out)
	}
}
