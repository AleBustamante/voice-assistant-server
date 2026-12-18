//go:build integration

package integration

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/hafix"
)

// homeAssistant is a Home Assistant demo instance running in Docker.
type homeAssistant struct {
	*hafix.Instance
	lightID   string
	switchID  string
	areaID    string
	areaCount int
}

func startHomeAssistant(root string, startupTimeout time.Duration) (*homeAssistant, error) {
	configPath := filepath.Join(root, "tests", "integration", "testdata", "homeassistant", "configuration.yaml")
	inst, err := hafix.StartEphemeral(configPath, startupTimeout)
	if err != nil {
		return nil, err
	}
	h := &homeAssistant{Instance: inst}
	if err := h.bootstrap(startupTimeout); err != nil {
		h.Cleanup()
		return nil, err
	}
	if err := h.configureFixture(startupTimeout); err != nil {
		h.Cleanup()
		return nil, err
	}
	return h, nil
}

func checkDocker() error {
	return hafix.CheckDocker(true)
}

func (h *homeAssistant) cleanup() {
	h.Cleanup()
}

func (h *homeAssistant) bootstrap(startupTimeout time.Duration) error {
	_ = startupTimeout
	return h.Instance.Bootstrap("Integration Test", "integration", "integration-test-password-123", 365)
}

func (h *homeAssistant) configureFixture(startupTimeout time.Duration) error {
	// Wait for the demo light and switch states to appear.
	deadline := time.Now().Add(startupTimeout)
	var states map[string]string
	for {
		st, err := h.FetchStates()
		if err == nil {
			states = st
			hasLight, hasSwitch := false, false
			for id := range st {
				if strings.HasPrefix(id, "light.") {
					hasLight = true
				}
				if strings.HasPrefix(id, "switch.") {
					hasSwitch = true
				}
			}
			if hasLight && hasSwitch {
				break
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for demo light and switch states")
		}
		time.Sleep(500 * time.Millisecond)
	}

	allIDs := make([]string, 0, len(states))
	for id := range states {
		allIDs = append(allIDs, id)
	}
	sort.Strings(allIDs)
	lightID, switchID := "", ""
	for _, id := range allIDs {
		if lightID == "" && strings.HasPrefix(id, "light.") {
			lightID = id
		}
		if switchID == "" && strings.HasPrefix(id, "switch.") {
			switchID = id
		}
	}
	if lightID == "" || switchID == "" {
		return fmt.Errorf("demo light or switch not found")
	}
	h.lightID = lightID
	h.switchID = switchID

	conn, err := hafix.DialWS(h.BaseURL, h.Token)
	if err != nil {
		return err
	}
	defer conn.Close()

	// Create the Sala area if it does not exist, then read the final list.
	areaID, areaCount, err := hafix.EnsureArea(conn, "Sala")
	if err != nil {
		return err
	}
	h.areaCount = areaCount
	h.areaID = areaID

	for _, id := range []string{lightID, switchID} {
		if err := hafix.AssignArea(conn, id, areaID); err != nil {
			return fmt.Errorf("assign area to %s: %w", id, err)
		}
	}

	// The model and the recorded commands are in Spanish, so the fixture
	// entities need Spanish friendly names to match the emitted targets.
	fixtureNames := map[string]string{
		lightID:  "Luz de la sala",
		switchID: "Enchufe de la sala",
	}
	for _, id := range []string{lightID, switchID} {
		if err := hafix.RenameEntity(conn, id, fixtureNames[id]); err != nil {
			return fmt.Errorf("rename %s: %w", id, err)
		}
		if err := h.WaitFriendlyName(id, fixtureNames[id], 10*time.Second); err != nil {
			return err
		}
	}

	// Expose nothing, then expose only the fixture light and switch.
	if err := hafix.ExposeEntities(conn, allIDs, false); err != nil {
		return fmt.Errorf("hide all entities from conversation: %w", err)
	}
	if err := hafix.ExposeEntities(conn, []string{lightID, switchID}, true); err != nil {
		return fmt.Errorf("expose fixture entities: %w", err)
	}

	conversationIDs, err := hafix.ExposedConversation(conn)
	if err != nil {
		return err
	}
	want := []string{lightID, switchID}
	sort.Strings(want)
	if len(conversationIDs) != 2 || conversationIDs[0] != want[0] || conversationIDs[1] != want[1] {
		return fmt.Errorf("conversation exposure is %v, want %v", conversationIDs, want)
	}
	if _, err := conn.Call("config/area_registry/list", nil); err != nil {
		return err
	}
	for _, id := range []string{lightID, switchID} {
		if _, err := h.FetchState(id); err != nil {
			return fmt.Errorf("read fixture state %s: %w", id, err)
		}
	}
	return nil
}

func (h *homeAssistant) fetchState(entityID string) (string, error) {
	return h.FetchState(entityID)
}

func (h *homeAssistant) callService(domain, service, entityID string) error {
	return h.CallService(domain, service, entityID, nil)
}
