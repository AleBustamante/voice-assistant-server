// Package homeassistant implements the Home Assistant adapter: intent
// execution over REST, areas over REST templates, and exposed entities over
// the WebSocket API.
package homeassistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/config"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

var _ home.Service = (*Client)(nil)

const (
	intentPath   = "/api/intent/handle"
	templatePath = "/api/template"
	wsPath       = "/api/websocket"

	// areasTemplate renders one tab-separated line per area: id and name.
	areasTemplate = "{% for area in areas() | sort %}{{ area }}\t{{ area_name(area) }}\n{% endfor %}"

	// entitiesTemplate renders one tab-separated line per state: entity id,
	// friendly name, and area name.
	entitiesTemplate = "{% for s in states %}{{ s.entity_id }}\t{{ state_attr(s.entity_id, 'friendly_name') or '' }}\t{{ area_name(s.entity_id) or '' }}\n{% endfor %}"
)

// Client is the Home Assistant adapter.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
	wsTimeout  time.Duration
}

// New creates a client from the Home Assistant configuration.
func New(cfg config.HomeAssistant) (*Client, error) {
	u, err := url.Parse(cfg.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("home assistant URL must be an absolute http or https URL")
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("home assistant token is required")
	}
	timeout := cfg.Timeout()
	if timeout <= 0 {
		return nil, fmt.Errorf("home assistant timeout must be greater than zero")
	}
	return &Client{
		baseURL:    strings.TrimRight(u.String(), "/"),
		token:      cfg.Token,
		httpClient: &http.Client{Timeout: timeout},
		wsTimeout:  cfg.WebSocketTimeout(),
	}, nil
}

// MapToolCall translates a tool call into a Home Assistant intent request.
// Tool names match intent names, and arguments become the intent data.
func MapToolCall(call catalog.ToolCall) (home.IntentRequest, error) {
	if strings.TrimSpace(call.Name) == "" {
		return home.IntentRequest{}, fmt.Errorf("tool call has an empty tool name")
	}
	data := make(map[string]any, len(call.Arguments))
	for k, v := range call.Arguments {
		data[k] = v
	}
	return home.IntentRequest{Name: call.Name, Data: data}, nil
}

// Execute runs one validated tool call as a Home Assistant intent.
func (c *Client) Execute(ctx context.Context, call catalog.ToolCall) (home.IntentResult, error) {
	req, err := MapToolCall(call)
	if err != nil {
		return home.IntentResult{}, err
	}
	body, err := c.postJSON(ctx, intentPath, req)
	if err != nil {
		return home.IntentResult{}, err
	}
	var wire struct {
		ResponseType string `json:"response_type"`
		Speech       *struct {
			Plain *struct {
				Speech string `json:"speech"`
			} `json:"plain"`
		} `json:"speech"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		return home.IntentResult{}, fmt.Errorf("decode intent response: %w", err)
	}
	result := home.IntentResult{
		ResponseType: wire.ResponseType,
		Data:         wire.Data,
	}
	if wire.Speech != nil && wire.Speech.Plain != nil {
		result.Speech = wire.Speech.Plain.Speech
	}
	return result, nil
}

// Areas reads all areas through REST /api/template.
func (c *Client) Areas(ctx context.Context) ([]home.Area, error) {
	body, err := c.postJSON(ctx, templatePath, map[string]string{"template": areasTemplate})
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(body), "\r\n", "\n")
	areas := make([]home.Area, 0)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("decode areas response: unexpected line %q", line)
		}
		areas = append(areas, home.Area{ID: parts[0], Name: parts[1]})
	}
	sort.Slice(areas, func(i, j int) bool {
		if areas[i].Name == areas[j].Name {
			return areas[i].ID < areas[j].ID
		}
		return areas[i].Name < areas[j].Name
	})
	return areas, nil
}

type wsMessage struct {
	Type    string          `json:"type"`
	ID      uint64          `json:"id"`
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
	Message string          `json:"message"`
}

// ExposedEntities lists the entities exposed to the conversation assistant
// through the WebSocket command homeassistant/expose_entity/list.
func (c *Client) ExposedEntities(ctx context.Context) ([]home.Entity, error) {
	ctx, cancel := context.WithTimeout(ctx, c.wsTimeout)
	defer cancel()

	conn, _, err := websocket.Dial(ctx, c.websocketURL(), nil)
	if err != nil {
		return nil, fmt.Errorf("connect to home assistant websocket: %w", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	msg, err := readWS(ctx, conn)
	if err != nil {
		return nil, err
	}
	if msg.Type != "auth_required" {
		return nil, fmt.Errorf("home assistant websocket: got %q, want auth_required", msg.Type)
	}
	if err := writeWS(ctx, conn, map[string]any{"type": "auth", "access_token": c.token}); err != nil {
		return nil, err
	}
	msg, err = readWS(ctx, conn)
	if err != nil {
		return nil, err
	}
	if msg.Type == "auth_invalid" {
		return nil, fmt.Errorf("home assistant websocket authentication failed: %s", msg.Message)
	}
	if msg.Type != "auth_ok" {
		return nil, fmt.Errorf("home assistant websocket: got %q, want auth_ok", msg.Type)
	}

	if err := writeWS(ctx, conn, map[string]any{
		"id":   1,
		"type": "homeassistant/expose_entity/list",
	}); err != nil {
		return nil, err
	}
	for {
		msg, err = readWS(ctx, conn)
		if err != nil {
			return nil, err
		}
		if msg.Type != "result" || msg.ID != 1 {
			continue
		}
		if !msg.Success {
			return nil, fmt.Errorf("home assistant expose_entity/list failed: %s", msg.Message)
		}
		break
	}

	var result struct {
		ExposedEntities map[string]map[string]bool `json:"exposed_entities"`
	}
	if err := json.Unmarshal(msg.Result, &result); err != nil {
		return nil, fmt.Errorf("decode exposed entities response: %w", err)
	}
	ids := make([]string, 0, len(result.ExposedEntities))
	for id, assistants := range result.ExposedEntities {
		if assistants["conversation"] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return []home.Entity{}, nil
	}
	details, err := c.entityDetails(ctx)
	if err != nil {
		return nil, err
	}
	entities := make([]home.Entity, 0, len(ids))
	for _, id := range ids {
		d := details[id]
		entities = append(entities, home.Entity{
			ID:           id,
			Domain:       domainOf(id),
			FriendlyName: d.friendlyName,
			Area:         d.area,
		})
	}
	sort.Slice(entities, func(i, j int) bool { return entities[i].ID < entities[j].ID })
	return entities, nil
}

type entityDetail struct {
	friendlyName string
	area         string
}

// entityDetails reads friendly names and areas for all states through one REST
// template query.
func (c *Client) entityDetails(ctx context.Context) (map[string]entityDetail, error) {
	body, err := c.postJSON(ctx, templatePath, map[string]string{"template": entitiesTemplate})
	if err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(string(body), "\r\n", "\n")
	details := make(map[string]entityDetail)
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			return nil, fmt.Errorf("decode entity details response: unexpected line %q", line)
		}
		d := entityDetail{friendlyName: parts[1]}
		if len(parts) == 3 {
			d.area = parts[2]
		}
		details[parts[0]] = d
	}
	return details, nil
}

func (c *Client) postJSON(ctx context.Context, path string, payload any) ([]byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request for %s: %w", path, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("build request for %s: %w", path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("home assistant %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return nil, fmt.Errorf("home assistant %s: status %d: %s", path, resp.StatusCode, snippet)
	}
	return body, nil
}

func (c *Client) websocketURL() string {
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return c.baseURL + wsPath
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	u.Path = strings.TrimRight(u.Path, "/") + wsPath
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func readWS(ctx context.Context, conn *websocket.Conn) (wsMessage, error) {
	_, data, err := conn.Read(ctx)
	if err != nil {
		return wsMessage{}, fmt.Errorf("read home assistant websocket: %w", err)
	}
	var msg wsMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return wsMessage{}, fmt.Errorf("decode home assistant websocket message: %w", err)
	}
	return msg, nil
}

func writeWS(ctx context.Context, conn *websocket.Conn, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode home assistant websocket message: %w", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		return fmt.Errorf("write home assistant websocket: %w", err)
	}
	return nil
}

func domainOf(entityID string) string {
	if i := strings.IndexByte(entityID, '.'); i > 0 {
		return entityID[:i]
	}
	return ""
}
