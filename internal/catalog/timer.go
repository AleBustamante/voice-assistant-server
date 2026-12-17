package catalog

// timerTools lists the eight native Home Assistant timer intents. The server
// intercepts these calls and handles them in Go; they never reach Home
// Assistant.
var timerTools = map[string]bool{
	"HassStartTimer":      true,
	"HassCancelTimer":     true,
	"HassCancelAllTimers": true,
	"HassIncreaseTimer":   true,
	"HassDecreaseTimer":   true,
	"HassPauseTimer":      true,
	"HassUnpauseTimer":    true,
	"HassTimerStatus":     true,
}

// IsTimerTool reports whether the tool name is one of the timer intents.
func IsTimerTool(name string) bool {
	return timerTools[name]
}
