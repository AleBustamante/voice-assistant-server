// Package home defines the interface the home service needs from Home
// Assistant and the shared result types.
package home

import (
	"context"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
)

// Area is one Home Assistant area. Only ID and Name are read today; the
// entity-to-area relation is not available yet (see
// docs/dev/explanation/home-service.md).
type Area struct {
	ID   string
	Name string
}

// Entity is one Home Assistant entity exposed to the assistant. Only ID and
// Domain are read today; friendly names are not available yet (see
// docs/dev/explanation/home-service.md).
type Entity struct {
	ID     string
	Domain string
}

// IntentRequest is the payload Home Assistant accepts on POST /api/intent/handle.
type IntentRequest struct {
	Name string         `json:"name"`
	Data map[string]any `json:"data"`
}

// IntentResult is the relevant part of a Home Assistant intent response.
type IntentResult struct {
	ResponseType string         `json:"response_type"`
	Speech       string         `json:"speech"`
	Data         map[string]any `json:"data"`
}

// Service is the interface the home service consumes.
type Service interface {
	Execute(ctx context.Context, call catalog.ToolCall) (IntentResult, error)
	ExposedEntities(ctx context.Context) ([]Entity, error)
	Areas(ctx context.Context) ([]Area, error)
}
