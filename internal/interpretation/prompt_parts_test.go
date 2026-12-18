package interpretation

import (
	"strings"
	"testing"

	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

func TestBuildPromptPartsReconstructsPrompt(t *testing.T) {
	cat := `[{"name": "HassTurnOn"}]`
	entities := []home.Entity{
		{ID: "light.b", Domain: "light", FriendlyName: "B", Area: "Sala"},
		{ID: "light.a", Domain: "light", FriendlyName: "A", Area: "Sala"},
	}
	req := Request{Transcript: "enciende la luz", Area: "Sala", Entities: entities}
	prefix, suffix := BuildPromptParts(req, cat)
	if got, want := prefix+suffix, BuildPrompt(req, cat); got != want {
		t.Fatalf("prefix+suffix differs from BuildPrompt:\n%s\n--- want ---\n%s", got, want)
	}
	const wantPrefixStart = "<|startoftext|><|im_start|>system\n"
	const wantSuffix = "enciende la luz<|im_end|>\n<|im_start|>assistant\n"
	if !strings.HasPrefix(prefix, wantPrefixStart) {
		t.Errorf("prefix does not start with system turn: %q", prefix)
	}
	if !strings.HasSuffix(prefix, "<|im_end|>\n<|im_start|>user\n") {
		t.Errorf("prefix does not open the user turn: %q", prefix)
	}
	if suffix != wantSuffix {
		t.Errorf("suffix = %q, want %q", suffix, wantSuffix)
	}
}

func TestBuildPromptPartsEmptyEntitiesAndMultipleAreas(t *testing.T) {
	p1, _ := BuildPromptParts(Request{Area: "Sala", Entities: nil}, "[]")
	p2, _ := BuildPromptParts(Request{Area: "Cocina", Entities: nil}, "[]")
	if p1 == p2 {
		t.Error("prefix is equal for different satellite areas")
	}
	if !strings.Contains(p1, "Estás en el área «Sala»") || !strings.Contains(p1, "List of tools: []") {
		t.Errorf("unexpected prefix:\n%s", p1)
	}
	if strings.Contains(p1, "- names:") {
		t.Errorf("empty entities rendered an entity line:\n%s", p1)
	}
}
