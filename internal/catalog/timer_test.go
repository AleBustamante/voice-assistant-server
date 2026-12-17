package catalog

import (
	"testing"
)

func TestIsTimerTool(t *testing.T) {
	wantTimers := map[string]bool{
		"HassStartTimer":      true,
		"HassCancelTimer":     true,
		"HassCancelAllTimers": true,
		"HassIncreaseTimer":   true,
		"HassDecreaseTimer":   true,
		"HassPauseTimer":      true,
		"HassUnpauseTimer":    true,
		"HassTimerStatus":     true,
	}

	c, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	found := 0
	for _, tool := range c.Tools() {
		want := wantTimers[tool.Name]
		if got := IsTimerTool(tool.Name); got != want {
			t.Errorf("IsTimerTool(%q) = %v, want %v", tool.Name, got, want)
		}
		if want {
			found++
		}
	}
	if found != len(wantTimers) {
		t.Errorf("catalog has %d timer tools, want %d", found, len(wantTimers))
	}
	if IsTimerTool("") {
		t.Error("IsTimerTool(\"\") = true, want false")
	}
	if IsTimerTool("HassDoesNotExist") {
		t.Error("IsTimerTool(unknown) = true, want false")
	}
}
