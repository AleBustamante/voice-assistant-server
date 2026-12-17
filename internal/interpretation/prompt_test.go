package interpretation

import (
	"testing"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

func TestBuildPromptGolden(t *testing.T) {
	cat, err := catalog.Parse([]byte(`[{"type":"function","function":{"name":"HassTurnOn","description":"Enciende.","parameters":{"type":"object","properties":{"area":{"type":"string"}},"required":[]}}}]`))
	if err != nil {
		t.Fatalf("catalog.Parse: %v", err)
	}
	req := Request{
		Transcript: "enciende la lámpara",
		Area:       "Sala",
		Entities: []home.Entity{
			{ID: "fan.dormitorio", Domain: "fan", FriendlyName: "Ventilador"},
			{ID: "light.sala", Domain: "light", FriendlyName: "Lámpara", Area: "Sala"},
		},
	}
	want := "<|startoftext|><|im_start|>system\n" +
		"You are a model that can do function calling with the following functions\n" +
		"Eres el intérprete de comandos de voz de una casa inteligente. Responde con llamadas a herramientas para controlar la casa. Si el pedido es ambiguo, no se puede cumplir con las herramientas o el dispositivo no existe, responde con una frase breve en español.\n" +
		"Estás en el área «Sala»; los comandos genéricos («enciende las luces») deben dirigirse a esta área.\n" +
		"Static Context: An overview of the areas and the devices in this smart home:\n" +
		"- names: Lámpara\n  domain: light\n  areas: Sala\n" +
		"- names: Ventilador\n  domain: fan\n" +
		"List of tools: " + cat.FlatToolsJSON() +
		"<|im_end|>\n<|im_start|>user\n" +
		"enciende la lámpara<|im_end|>\n<|im_start|>assistant\n"
	got := BuildPrompt(req, cat.FlatToolsJSON())
	if got != want {
		t.Errorf("BuildPrompt mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestBuildPromptIsDeterministic(t *testing.T) {
	req := Request{
		Transcript: "hola",
		Area:       "Sala",
		Entities: []home.Entity{
			{ID: "light.b", Domain: "light", FriendlyName: "B", Area: "Sala"},
			{ID: "light.a", Domain: "light", FriendlyName: "A", Area: "Sala"},
		},
	}
	a := BuildPrompt(req, "[]")
	b := BuildPrompt(req, "[]")
	if a != b {
		t.Error("BuildPrompt is not deterministic")
	}
	// Reversed input gives the same prompt.
	req.Entities[0], req.Entities[1] = req.Entities[1], req.Entities[0]
	if c := BuildPrompt(req, "[]"); c != a {
		t.Error("BuildPrompt depends on input entity order")
	}
}
