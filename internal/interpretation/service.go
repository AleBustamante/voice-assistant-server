package interpretation

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/demolog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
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

// CachedRuntime is the optional runtime extension that restores a saved prompt
// prefix state per satellite before generating the command suffix.
type CachedRuntime interface {
	Runtime
	PreparePrompt(ctx context.Context, key, prefix string) error
	GenerateCached(ctx context.Context, key, suffix string) (string, error)
}

// Result is the interpretation outcome. Text is set for negative requests and
// fallback responses; Calls is set when validated tool calls must run.
type Result struct {
	Text  string
	Calls []catalog.ToolCall
	Cache string // "hit", "miss", or "none"
}

// Service builds prompts, invokes the SLM, parses completions, and validates
// tool calls.
type Service struct {
	catalog  *catalog.Catalog
	runtime  Runtime
	logger   *log.Logger
	observer demolog.Observer

	mu       sync.Mutex
	prepared map[string][32]byte
}

// New creates an interpretation service.
func New(cat *catalog.Catalog, rt Runtime, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.Default()
	}
	return &Service{
		catalog:  cat,
		runtime:  rt,
		logger:   logger,
		prepared: make(map[string][32]byte),
	}
}

// SetObserver installs an optional local event observer for demo mode.
func (s *Service) SetObserver(obs demolog.Observer) {
	s.observer = obs
}

func (s *Service) observe(ev demolog.Event) {
	if s.observer != nil {
		s.observer.Observe(ev)
	}
}

// Prepare processes and caches the system prompt prefix for one satellite. It
// returns true when the prefix was processed (new or changed) and false when
// the cached state already matches the current entities and area.
func (s *Service) Prepare(ctx context.Context, satelliteID, area string, entities []home.Entity) (bool, error) {
	cached, ok := s.runtime.(CachedRuntime)
	if !ok || satelliteID == "" {
		return false, nil
	}
	prefix, _ := BuildPromptParts(Request{Area: area, Entities: entities}, s.catalog.FlatToolsJSON())
	digest := sha256.Sum256([]byte(prefix))

	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.prepared[satelliteID]; ok && current == digest {
		return false, nil
	}
	if err := cached.PreparePrompt(ctx, satelliteID, prefix); err != nil {
		return false, fmt.Errorf("prepare prompt cache for satellite %s: %w", satelliteID, err)
	}
	s.prepared[satelliteID] = digest
	return true, nil
}

// Interpret runs one command interpretation. On parse, validation, or timer
// rejection it returns a short Spanish text and an error for the local log.
func (s *Service) Interpret(ctx context.Context, req Request) (res Result, err error) {
	start := time.Now()
	cache := "none"
	negative := false
	defer func() {
		res.Cache = cache
		outcome := "ok"
		if err != nil {
			outcome = "error"
		}
		s.observe(demolog.Event{
			Kind:         demolog.KindInterpret,
			Satellite:    req.SatelliteID,
			Duration:     time.Since(start),
			Cache:        cache,
			Negative:     negative && err == nil,
			Calls:        res.Calls,
			EntitiesList: req.Entities,
			Outcome:      outcome,
		})
	}()

	flat := s.catalog.FlatToolsJSON()
	prefix, suffix := BuildPromptParts(req, flat)

	var raw string
	if cached, ok := s.runtime.(CachedRuntime); ok && req.SatelliteID != "" {
		digest := sha256.Sum256([]byte(prefix))
		s.mu.Lock()
		need := s.prepared[req.SatelliteID] != digest
		if need {
			cache = "miss"
			err = cached.PreparePrompt(ctx, req.SatelliteID, prefix)
			if err == nil {
				s.prepared[req.SatelliteID] = digest
			}
		} else {
			cache = "hit"
		}
		s.mu.Unlock()
		if err != nil {
			return Result{Text: ResponseGenericError}, fmt.Errorf("interpretation: prepare prompt cache: %w", err)
		}
		raw, err = cached.GenerateCached(ctx, req.SatelliteID, suffix)
	} else {
		raw, err = s.runtime.Generate(ctx, prefix+suffix)
	}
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
		negative = true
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
