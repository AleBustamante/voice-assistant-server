// Package homeservice keeps a valid snapshot of the Home Assistant entities
// and areas and executes validated tool calls against the home.
//
// Current limitations (see docs/dev/explanation/home-service.md): the snapshot
// only stores what the Home Assistant adapter returns. Entity holds ID and
// Domain, and Area holds ID and Name. Entity friendly names and the
// entity-to-area relation are not available yet; the interpretation plan must
// extend home.Entity, home.Area, and the adapter before it can build a full
// home context.
package homeservice

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

// Snapshot is one valid read of the exposed entities and areas.
type Snapshot struct {
	Entities   []home.Entity
	Areas      []home.Area
	Generation uint64
}

// Result is the outcome of one tool call in a batch.
type Result struct {
	Call   catalog.ToolCall
	Result home.IntentResult
	Err    error
}

// Home is the interface the orchestrator uses for the home service.
type Home interface {
	Snapshot() Snapshot
	Changes() <-chan struct{}
	Reload(ctx context.Context) error
	Execute(ctx context.Context, calls []catalog.ToolCall) ([]Result, error)
}

// Service is the home service implementation.
type Service struct {
	catalog  *catalog.Catalog
	backend  home.Service
	interval time.Duration
	logger   *log.Logger

	refreshMu sync.Mutex

	mu       sync.Mutex
	snapshot Snapshot
	changes  chan struct{}
}

var _ Home = (*Service)(nil)

// New creates a home service with an empty snapshot.
func New(cat *catalog.Catalog, backend home.Service, interval time.Duration, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.Default()
	}
	return &Service{
		catalog:  cat,
		backend:  backend,
		interval: interval,
		logger:   logger,
		changes:  make(chan struct{}, 1),
	}
}

// Snapshot returns a copy of the current snapshot.
func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{
		Entities:   append([]home.Entity(nil), s.snapshot.Entities...),
		Areas:      append([]home.Area(nil), s.snapshot.Areas...),
		Generation: s.snapshot.Generation,
	}
}

// Changes returns a channel that receives a signal when a refresh replaces
// the snapshot with different content. The channel holds one pending signal.
func (s *Service) Changes() <-chan struct{} {
	return s.changes
}

// Run refreshes once at start and then on every interval until ctx is done.
func (s *Service) Run(ctx context.Context) {
	_ = s.Refresh(ctx)

	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.Refresh(ctx)
		}
	}
}

// Reload refreshes the snapshot now.
func (s *Service) Reload(ctx context.Context) error {
	return s.Refresh(ctx)
}

// Refresh reads entities and areas and replaces the snapshot only if both
// reads succeed. A failed refresh keeps the previous valid snapshot.
func (s *Service) Refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()

	entities, err := s.backend.ExposedEntities(ctx)
	if err != nil {
		wrapped := fmt.Errorf("refresh home snapshot: exposed entities: %w", err)
		s.logger.Printf("home service: %v", wrapped)
		return wrapped
	}
	areas, err := s.backend.Areas(ctx)
	if err != nil {
		wrapped := fmt.Errorf("refresh home snapshot: areas: %w", err)
		s.logger.Printf("home service: %v", wrapped)
		return wrapped
	}

	s.mu.Lock()
	old := s.snapshot
	changed := !sameContent(old.Entities, old.Areas, entities, areas)
	s.snapshot = Snapshot{
		Entities:   append([]home.Entity{}, entities...),
		Areas:      append([]home.Area{}, areas...),
		Generation: old.Generation + 1,
	}
	gen := s.snapshot.Generation
	s.mu.Unlock()

	if changed {
		select {
		case s.changes <- struct{}{}:
		default:
		}
	}
	s.logger.Printf("home snapshot refreshed: %d entities, %d areas (generation %d)", len(entities), len(areas), gen)
	return nil
}

// Execute validates a batch of tool calls and runs it. If any call is invalid
// or is a timer tool, the whole batch fails and nothing is sent to Home
// Assistant. Calls to different targets run in parallel; calls to the same
// target run in sequence. One failed call does not cancel the others.
func (s *Service) Execute(ctx context.Context, calls []catalog.ToolCall) ([]Result, error) {
	for i, call := range calls {
		if catalog.IsTimerTool(call.Name) {
			return nil, fmt.Errorf("tool call %d (%s): timer tools are handled by the server and never sent to Home Assistant", i, call.Name)
		}
		if err := s.catalog.Validate(call); err != nil {
			return nil, fmt.Errorf("tool call %d: %w", i, err)
		}
	}

	results := make([]Result, len(calls))

	groups := make(map[string][]int)
	order := make([]string, 0)
	for i, call := range calls {
		target := targetOf(call)
		if _, ok := groups[target]; !ok {
			order = append(order, target)
		}
		groups[target] = append(groups[target], i)
	}

	var wg sync.WaitGroup
	for _, target := range order {
		indices := groups[target]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, i := range indices {
				res, err := s.backend.Execute(ctx, calls[i])
				results[i] = Result{Call: calls[i], Result: res, Err: err}
			}
		}()
	}
	wg.Wait()
	return results, nil
}

func targetOf(call catalog.ToolCall) string {
	raw, ok := call.Arguments["name"]
	if !ok {
		return ""
	}
	name, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(name))
}

func sameContent(oldEntities []home.Entity, oldAreas []home.Area, entities []home.Entity, areas []home.Area) bool {
	if len(oldEntities) != len(entities) || len(oldAreas) != len(areas) {
		return false
	}
	for i := range entities {
		if oldEntities[i] != entities[i] {
			return false
		}
	}
	for i := range areas {
		if oldAreas[i] != areas[i] {
			return false
		}
	}
	return true
}
