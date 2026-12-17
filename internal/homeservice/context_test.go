package homeservice

import (
	"context"
	"testing"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

func TestSnapshotKeepsFriendlyNameAndArea(t *testing.T) {
	backend := &fakeBackend{}
	backend.setData(
		[]home.Entity{{ID: "light.sala", Domain: "light", FriendlyName: "Lámpara de lectura", Area: "Sala"}},
		[]home.Area{{ID: "sala", Name: "Sala"}},
	)
	svc := newTestService(t, backend, time.Hour)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	<-svc.Changes()
	snap := svc.Snapshot()
	if len(snap.Entities) != 1 || snap.Entities[0].FriendlyName != "Lámpara de lectura" || snap.Entities[0].Area != "Sala" {
		t.Fatalf("entities = %+v", snap.Entities)
	}

	backend.setData(
		[]home.Entity{{ID: "light.sala", Domain: "light", FriendlyName: "Lámpara de lectura", Area: "Cocina"}},
		[]home.Area{{ID: "sala", Name: "Sala"}},
	)
	if err := svc.Reload(context.Background()); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	waitForSignal(t, svc.Changes())
	if got := svc.Snapshot().Entities[0].Area; got != "Cocina" {
		t.Errorf("area = %q, want Cocina", got)
	}
}
