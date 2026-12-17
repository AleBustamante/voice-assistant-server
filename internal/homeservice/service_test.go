package homeservice

import (
	"context"
	"errors"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

type fakeBackend struct {
	mu          sync.Mutex
	entities    []home.Entity
	areas       []home.Area
	entitiesErr error
	areasErr    error
	calls       []catalog.ToolCall

	execFunc func(ctx context.Context, call catalog.ToolCall) (home.IntentResult, error)

	active    int32
	maxActive int32
}

func (f *fakeBackend) setData(entities []home.Entity, areas []home.Area) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entities = entities
	f.areas = areas
}

func (f *fakeBackend) setErrors(entitiesErr, areasErr error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entitiesErr = entitiesErr
	f.areasErr = areasErr
}

func (f *fakeBackend) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeBackend) ExposedEntities(ctx context.Context) ([]home.Entity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.entitiesErr != nil {
		return nil, f.entitiesErr
	}
	return append([]home.Entity(nil), f.entities...), nil
}

func (f *fakeBackend) Areas(ctx context.Context) ([]home.Area, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.areasErr != nil {
		return nil, f.areasErr
	}
	return append([]home.Area(nil), f.areas...), nil
}

func (f *fakeBackend) Execute(ctx context.Context, call catalog.ToolCall) (home.IntentResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	exec := f.execFunc
	f.mu.Unlock()

	if exec != nil {
		return exec(ctx, call)
	}
	return home.IntentResult{ResponseType: "action_done", Speech: "ok"}, nil
}

func newTestService(t *testing.T, backend *fakeBackend, interval time.Duration) *Service {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	return New(cat, backend, interval, log.New(io.Discard, "", 0))
}

func waitForSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for change signal")
	}
}

func TestInitialRefreshAndSnapshot(t *testing.T) {
	backend := &fakeBackend{}
	backend.setData(
		[]home.Entity{{ID: "light.cocina", Domain: "light"}},
		[]home.Area{{ID: "cocina", Name: "Cocina"}},
	)
	svc := newTestService(t, backend, time.Hour)

	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	snap := svc.Snapshot()
	if snap.Generation != 1 {
		t.Errorf("generation = %d, want 1", snap.Generation)
	}
	if len(snap.Entities) != 1 || snap.Entities[0].ID != "light.cocina" {
		t.Errorf("entities = %+v", snap.Entities)
	}
	if len(snap.Areas) != 1 || snap.Areas[0].Name != "Cocina" {
		t.Errorf("areas = %+v", snap.Areas)
	}
	waitForSignal(t, svc.Changes())
}

func TestFailedRefreshKeepsPreviousSnapshot(t *testing.T) {
	backend := &fakeBackend{}
	backend.setData(
		[]home.Entity{{ID: "light.cocina", Domain: "light"}},
		[]home.Area{{ID: "cocina", Name: "Cocina"}},
	)
	svc := newTestService(t, backend, time.Hour)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	<-svc.Changes()

	backend.setErrors(nil, errors.New("areas down"))
	if err := svc.Reload(context.Background()); err == nil {
		t.Fatal("Reload succeeded, want error")
	}
	snap := svc.Snapshot()
	if snap.Generation != 1 || len(snap.Entities) != 1 || len(snap.Areas) != 1 {
		t.Errorf("snapshot changed after failed areas read: %+v", snap)
	}
	select {
	case <-svc.Changes():
		t.Error("change signaled after failed refresh")
	default:
	}

	backend.setErrors(errors.New("entities down"), nil)
	if err := svc.Reload(context.Background()); err == nil {
		t.Fatal("Reload succeeded, want error")
	}
	snap = svc.Snapshot()
	if snap.Generation != 1 || len(snap.Entities) != 1 {
		t.Errorf("snapshot changed after failed entities read: %+v", snap)
	}
}

func TestChangesOnlyOnContentChange(t *testing.T) {
	backend := &fakeBackend{}
	backend.setData(
		[]home.Entity{{ID: "light.cocina", Domain: "light"}},
		[]home.Area{{ID: "cocina", Name: "Cocina"}},
	)
	svc := newTestService(t, backend, time.Hour)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	waitForSignal(t, svc.Changes())

	// Same content: generation advances, no change signal.
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if svc.Snapshot().Generation != 2 {
		t.Errorf("generation = %d, want 2", svc.Snapshot().Generation)
	}
	select {
	case <-svc.Changes():
		t.Error("change signaled for equal content")
	default:
	}

	backend.setData(
		[]home.Entity{{ID: "light.cocina", Domain: "light"}, {ID: "switch.tv", Domain: "switch"}},
		[]home.Area{{ID: "cocina", Name: "Cocina"}},
	)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	waitForSignal(t, svc.Changes())
	if svc.Snapshot().Generation != 3 {
		t.Errorf("generation = %d, want 3", svc.Snapshot().Generation)
	}
}

func TestRunRefreshesPeriodicallyAndStops(t *testing.T) {
	backend := &fakeBackend{}
	backend.setData(
		[]home.Entity{{ID: "light.cocina", Domain: "light"}},
		[]home.Area{{ID: "cocina", Name: "Cocina"}},
	)
	svc := newTestService(t, backend, 10*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		svc.Run(ctx)
		close(done)
	}()

	deadline := time.Now().Add(time.Second)
	for svc.Snapshot().Generation < 2 {
		if time.Now().After(deadline) {
			t.Fatal("periodic refresh did not run")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop on context cancel")
	}
}

func TestExecuteRejectsInvalidBatchBeforeAnyBackendCall(t *testing.T) {
	backend := &fakeBackend{}
	svc := newTestService(t, backend, time.Hour)
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	_ = cat

	calls := []catalog.ToolCall{
		{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz", "domain": []string{"light"}}},
		{Name: "HassDoesNotExist"},
	}
	results, err := svc.Execute(context.Background(), calls)
	if err == nil {
		t.Fatal("Execute succeeded, want error")
	}
	if results != nil {
		t.Errorf("results = %+v, want nil", results)
	}
	if backend.callCount() != 0 {
		t.Errorf("backend called %d times, want 0", backend.callCount())
	}
}

func TestExecuteRejectsTimerTool(t *testing.T) {
	backend := &fakeBackend{}
	svc := newTestService(t, backend, time.Hour)
	calls := []catalog.ToolCall{
		{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz", "domain": []string{"light"}}},
		{Name: "HassStartTimer", Arguments: map[string]any{"minutes": 5}},
	}
	results, err := svc.Execute(context.Background(), calls)
	if err == nil {
		t.Fatal("Execute succeeded, want error")
	}
	if results != nil {
		t.Errorf("results = %+v, want nil", results)
	}
	if backend.callCount() != 0 {
		t.Errorf("backend called %d times, want 0", backend.callCount())
	}
}

func TestExecuteParallelDifferentTargets(t *testing.T) {
	backend := &fakeBackend{}
	backend.execFunc = func(ctx context.Context, call catalog.ToolCall) (home.IntentResult, error) {
		n := atomic.AddInt32(&backend.active, 1)
		for {
			old := atomic.LoadInt32(&backend.maxActive)
			if n <= old || atomic.CompareAndSwapInt32(&backend.maxActive, old, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(&backend.active, -1)
		return home.IntentResult{Speech: call.Name}, nil
	}
	svc := newTestService(t, backend, time.Hour)
	calls := []catalog.ToolCall{
		{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz sala", "domain": []string{"light"}}},
		{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz cocina", "domain": []string{"light"}}},
	}
	results, err := svc.Execute(context.Background(), calls)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(results) != 2 || results[0].Err != nil || results[1].Err != nil {
		t.Fatalf("results = %+v", results)
	}
	if results[0].Result.Speech != "HassTurnOn" || results[1].Result.Speech != "HassTurnOn" {
		t.Errorf("unexpected results: %+v", results)
	}
	if got := atomic.LoadInt32(&backend.maxActive); got < 2 {
		t.Errorf("max concurrent calls = %d, want 2", got)
	}
}

func TestExecuteSequentialSameTarget(t *testing.T) {
	backend := &fakeBackend{}
	backend.execFunc = func(ctx context.Context, call catalog.ToolCall) (home.IntentResult, error) {
		n := atomic.AddInt32(&backend.active, 1)
		for {
			old := atomic.LoadInt32(&backend.maxActive)
			if n <= old || atomic.CompareAndSwapInt32(&backend.maxActive, old, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt32(&backend.active, -1)
		return home.IntentResult{Speech: "ok"}, nil
	}
	svc := newTestService(t, backend, time.Hour)
	calls := []catalog.ToolCall{
		{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz sala", "domain": []string{"light"}}},
		{Name: "HassTurnOff", Arguments: map[string]any{"name": "  luz SALA ", "domain": []string{"light"}}},
	}
	results, err := svc.Execute(context.Background(), calls)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(results) != 2 || results[0].Call.Name != "HassTurnOn" || results[1].Call.Name != "HassTurnOff" {
		t.Errorf("results = %+v", results)
	}
	if got := atomic.LoadInt32(&backend.maxActive); got != 1 {
		t.Errorf("max concurrent calls = %d, want 1", got)
	}
	if backend.callCount() != 2 {
		t.Errorf("backend called %d times, want 2", backend.callCount())
	}
}

func TestExecuteIsolatesCallErrors(t *testing.T) {
	backend := &fakeBackend{}
	backend.execFunc = func(ctx context.Context, call catalog.ToolCall) (home.IntentResult, error) {
		if call.Name == "HassTurnOff" {
			return home.IntentResult{}, errors.New("entity not found")
		}
		return home.IntentResult{ResponseType: "action_done", Speech: "hecho"}, nil
	}
	svc := newTestService(t, backend, time.Hour)
	calls := []catalog.ToolCall{
		{Name: "HassTurnOn", Arguments: map[string]any{"name": "Luz sala", "domain": []string{"light"}}},
		{Name: "HassTurnOff", Arguments: map[string]any{"name": "Luz cocina", "domain": []string{"light"}}},
	}
	results, err := svc.Execute(context.Background(), calls)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if results[0].Err != nil || results[0].Result.Speech != "hecho" {
		t.Errorf("first result = %+v", results[0])
	}
	if results[1].Err == nil {
		t.Errorf("second result error = nil, want error")
	}
}
