package interpretation

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

type fakeCachedRuntime struct {
	mu          sync.Mutex
	out         string
	prepares    []string
	cachedCalls []string
	fullCalls   int
	prepared    map[string]string
}

func (f *fakeCachedRuntime) Generate(ctx context.Context, prompt string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fullCalls++
	return f.out, nil
}

func (f *fakeCachedRuntime) PreparePrompt(ctx context.Context, key, prefix string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.prepared == nil {
		f.prepared = make(map[string]string)
	}
	f.prepares = append(f.prepares, key)
	f.prepared[key] = prefix
	return nil
}

func (f *fakeCachedRuntime) GenerateCached(ctx context.Context, key, suffix string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.prepared[key]; !ok {
		return "", fmt.Errorf("cache key %q not prepared", key)
	}
	f.cachedCalls = append(f.cachedCalls, key)
	return f.out, nil
}

func newCachedTestService(t *testing.T, rt Runtime) *Service {
	t.Helper()
	svc := newTestService(t, rt)
	return svc
}

func TestCachedInterpretPreparesOnceAndReuses(t *testing.T) {
	rt := &fakeCachedRuntime{out: "No encuentro ese dispositivo.<|im_end|>"}
	svc := newCachedTestService(t, rt)
	req := Request{SatelliteID: "salon", Transcript: "enciende el horno", Area: "Sala"}
	res, err := svc.Interpret(context.Background(), req)
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if res.Cache != "miss" {
		t.Errorf("first Cache = %q, want miss", res.Cache)
	}
	res, err = svc.Interpret(context.Background(), req)
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if res.Cache != "hit" {
		t.Errorf("second Cache = %q, want hit", res.Cache)
	}
	if len(rt.prepares) != 1 {
		t.Errorf("prepares = %d, want 1", len(rt.prepares))
	}
	if len(rt.cachedCalls) != 2 || rt.fullCalls != 0 {
		t.Errorf("cachedCalls = %d, fullCalls = %d", len(rt.cachedCalls), rt.fullCalls)
	}
}

func TestCachedInterpretInvalidatesOnEntityChange(t *testing.T) {
	rt := &fakeCachedRuntime{out: "No encuentro ese dispositivo.<|im_end|>"}
	svc := newCachedTestService(t, rt)
	req := Request{
		SatelliteID: "salon",
		Transcript:  "enciende la luz",
		Area:        "Sala",
		Entities:    []home.Entity{{ID: "light.a", Domain: "light", FriendlyName: "Luz A", Area: "Sala"}},
	}
	if _, err := svc.Interpret(context.Background(), req); err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	req.Entities = append(req.Entities, home.Entity{ID: "switch.b", Domain: "switch", FriendlyName: "Enchufe B", Area: "Sala"})
	res, err := svc.Interpret(context.Background(), req)
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if res.Cache != "miss" {
		t.Errorf("Cache = %q, want miss after entity change", res.Cache)
	}
	if len(rt.prepares) != 2 {
		t.Errorf("prepares = %d, want 2", len(rt.prepares))
	}
}

func TestPrepareCachePerSatellite(t *testing.T) {
	rt := &fakeCachedRuntime{out: "No encuentro ese dispositivo.<|im_end|>"}
	svc := newCachedTestService(t, rt)
	entities := []home.Entity{{ID: "light.a", Domain: "light", FriendlyName: "Luz A", Area: "Sala"}}
	changed, err := svc.Prepare(context.Background(), "salon", "Sala", entities)
	if err != nil || !changed {
		t.Fatalf("Prepare salon = %v, %v; want changed", changed, err)
	}
	changed, err = svc.Prepare(context.Background(), "salon", "Sala", entities)
	if err != nil || changed {
		t.Fatalf("Prepare salon again = %v, %v; want unchanged", changed, err)
	}
	changed, err = svc.Prepare(context.Background(), "dormitorio", "Dormitorio", entities)
	if err != nil || !changed {
		t.Fatalf("Prepare dormitorio = %v, %v; want changed", changed, err)
	}
	if len(rt.prepares) != 2 {
		t.Fatalf("prepares = %v, want salon and dormitorio", rt.prepares)
	}

	res, err := svc.Interpret(context.Background(), Request{SatelliteID: "salon", Transcript: "hola", Area: "Sala", Entities: entities})
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if res.Cache != "hit" {
		t.Errorf("Cache = %q, want hit after Prepare", res.Cache)
	}
}

func TestInterpretFallsBackWithoutCacheRuntime(t *testing.T) {
	rt := &fakeRuntime{out: "No encuentro ese dispositivo.<|im_end|>"}
	svc := newTestService(t, rt)
	res, err := svc.Interpret(context.Background(), Request{SatelliteID: "salon", Transcript: "hola", Area: "Sala"})
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if res.Cache != "none" {
		t.Errorf("Cache = %q, want none", res.Cache)
	}
}
