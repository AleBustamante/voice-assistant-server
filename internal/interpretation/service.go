package interpretation

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
)

// Short Spanish responses used when the model output cannot be executed.
const (
	ResponseGenericError     = "No pude procesar el comando."
	ResponseInvalidOutput    = "No pude entender el comando."
	ResponseTimerUnsupported = "Los temporizadores todavía no están disponibles."
)

// Runtime invokes the SLM with a rendered prompt.
type Runtime interface {
	Generate(ctx context.Context, prompt string) (string, error)
}

// Result is the interpretation outcome. Text is set for negative requests and
// fallback responses; Calls is set when validated tool calls must run.
type Result struct {
	Text  string
	Calls []catalog.ToolCall
}

// Service builds prompts, invokes the SLM, parses completions, and validates
// tool calls.
type Service struct {
	catalog *catalog.Catalog
	runtime Runtime
	logger  *log.Logger
}

// New creates an interpretation service.
func New(cat *catalog.Catalog, rt Runtime, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.Default()
	}
	return &Service{catalog: cat, runtime: rt, logger: logger}
}

// Interpret runs one command interpretation. On parse, validation, or timer
// rejection it returns a short Spanish text and an error for the local log.
func (s *Service) Interpret(ctx context.Context, req Request) (Result, error) {
	prompt := BuildPrompt(req, s.catalog.FlatToolsJSON())
	raw, err := s.runtime.Generate(ctx, prompt)
	if err != nil {
		return Result{Text: ResponseGenericError}, fmt.Errorf("interpretation: generate: %w", err)
	}
	parsed, err := ParseCompletion(raw)
	if err != nil {
		return Result{Text: ResponseInvalidOutput}, fmt.Errorf("interpretation: %w", err)
	}
	if parsed.Kind == ParseText {
		if strings.TrimSpace(parsed.Text) == "" {
			return Result{Text: ResponseInvalidOutput}, fmt.Errorf("interpretation: empty negative text")
		}
		return Result{Text: parsed.Text}, nil
	}
	for i, call := range parsed.Calls {
		if catalog.IsTimerTool(call.Name) {
			return Result{Text: ResponseTimerUnsupported}, fmt.Errorf("interpretation: tool call %d (%s) is a timer tool", i, call.Name)
		}
		if err := s.catalog.Validate(call); err != nil {
			return Result{Text: ResponseInvalidOutput}, fmt.Errorf("interpretation: tool call %d: %w", i, err)
		}
	}
	return Result{Calls: parsed.Calls}, nil
}
