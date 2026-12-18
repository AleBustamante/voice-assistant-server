// Package interpretation builds the fine-tune prompt, parses LFM2.5 model
// completions, and validates tool calls against the catalog.
package interpretation

import (
	"sort"
	"strings"

	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

const (
	toolCallStart = "<|tool_call_start|>"
	toolCallEnd   = "<|tool_call_end|>"
	imEnd         = "<|im_end|>"
	endOfText     = "<|endoftext|>"
)

// Request is the input for one command interpretation.
type Request struct {
	SatelliteID string
	Transcript  string
	Area        string
	Entities    []home.Entity
}

// BuildPromptParts renders the prompt as the repeated system prefix and the
// per-command suffix. The prefix is the system turn plus the opening of the
// user turn; the suffix is the transcript plus the assistant turn opening.
// BuildPrompt returns prefix + suffix.
func BuildPromptParts(req Request, flatToolsJSON string) (prefix, suffix string) {
	entities := append([]home.Entity(nil), req.Entities...)
	sort.SliceStable(entities, func(i, j int) bool {
		if entities[i].FriendlyName != entities[j].FriendlyName {
			return entities[i].FriendlyName < entities[j].FriendlyName
		}
		return entities[i].ID < entities[j].ID
	})

	var system strings.Builder
	system.WriteString("You are a model that can do function calling with the following functions\n")
	system.WriteString("Eres el intérprete de comandos de voz de una casa inteligente. Responde con llamadas a herramientas para controlar la casa. Si el pedido es ambiguo, no se puede cumplir con las herramientas o el dispositivo no existe, responde con una frase breve en español.\n")
	system.WriteString("Estás en el área «")
	system.WriteString(req.Area)
	system.WriteString("»; los comandos genéricos («enciende las luces») deben dirigirse a esta área.\n")
	system.WriteString("Static Context: An overview of the areas and the devices in this smart home:\n")
	for _, e := range entities {
		name := e.FriendlyName
		if name == "" {
			name = e.ID
		}
		system.WriteString("- names: ")
		system.WriteString(name)
		system.WriteString("\n  domain: ")
		system.WriteString(e.Domain)
		if e.Area != "" {
			system.WriteString("\n  areas: ")
			system.WriteString(e.Area)
		}
		system.WriteByte('\n')
	}
	system.WriteString("List of tools: ")
	system.WriteString(flatToolsJSON)

	var b strings.Builder
	b.WriteString("<|startoftext|><|im_start|>system\n")
	b.WriteString(system.String())
	b.WriteString("<|im_end|>\n<|im_start|>user\n")
	prefix = b.String()

	var s strings.Builder
	s.WriteString(req.Transcript)
	s.WriteString("<|im_end|>\n<|im_start|>assistant\n")
	suffix = s.String()
	return prefix, suffix
}

// BuildPrompt renders the exact prompt used in the fine-tune: the training
// developer message mapped to system, the official LFM2.5 tool list, ChatML
// framing, and the user transcript.
func BuildPrompt(req Request, flatToolsJSON string) string {
	prefix, suffix := BuildPromptParts(req, flatToolsJSON)
	return prefix + suffix
}
