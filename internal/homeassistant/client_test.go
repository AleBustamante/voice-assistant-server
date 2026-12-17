package homeassistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/config"
)

const testToken = "test-secret-token"

func newTestClient(t *testing.T, baseURL string) *Client {
	t.Helper()
	c, err := New(config.HomeAssistant{
		URL:                     baseURL,
		Token:                   testToken,
		TimeoutSeconds:          2,
		WebSocketTimeoutSeconds: 2,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestMapToolCall(t *testing.T) {
	call := catalog.ToolCall{
		Name:      "HassTurnOn",
		Arguments: map[string]any{"area": "Sala", "domain": []string{"light"}},
	}
	req, err := MapToolCall(call)
	if err != nil {
		t.Fatalf("MapToolCall: %v", err)
	}
	if req.Name != "HassTurnOn" {
		t.Errorf("Name = %q", req.Name)
	}
	if !reflect.DeepEqual(req.Data, map[string]any{"area": "Sala", "domain": []string{"light"}}) {
		t.Errorf("Data = %v", req.Data)
	}
	call.Arguments["area"] = "Cocina"
	if req.Data["area"] != "Sala" {
		t.Error("MapToolCall did not copy arguments")
	}
	if _, err := MapToolCall(catalog.ToolCall{}); err == nil {
		t.Error("MapToolCall accepted empty name")
	}
}

func TestExecuteIntent(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody struct {
		Name string         `json:"name"`
		Data map[string]any `json:"data"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response_type":"action_done","speech":{"plain":{"speech":"Hecho"}},"data":{"ok":true}}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	call := catalog.ToolCall{
		Name:      "HassTurnOn",
		Arguments: map[string]any{"area": "Sala", "domain": []string{"light"}},
	}
	res, err := c.Execute(context.Background(), call)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if gotPath != "/api/intent/handle" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer "+testToken {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody.Name != "HassTurnOn" || gotBody.Data["area"] != "Sala" {
		t.Errorf("body = %+v", gotBody)
	}
	if res.ResponseType != "action_done" || res.Speech != "Hecho" {
		t.Errorf("result = %+v", res)
	}
	if res.Data["ok"] != true {
		t.Errorf("data = %v", res.Data)
	}
}

func TestExecuteIntentErrorHidesToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	_, err := c.Execute(context.Background(), catalog.ToolCall{Name: "HassGetCurrentDate"})
	if err == nil {
		t.Fatal("Execute succeeded, want error")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error contains token: %v", err)
	}
}

func TestAreas(t *testing.T) {
	var gotTemplate string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/template" {
			t.Errorf("path = %q", r.URL.Path)
		}
		var body struct {
			Template string `json:"template"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		gotTemplate = body.Template
		_, _ = w.Write([]byte("bedroom\tBedroom\nliving_room\tLiving Room\nkitchen\tKitchen\n"))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	areas, err := c.Areas(context.Background())
	if err != nil {
		t.Fatalf("Areas: %v", err)
	}
	if !strings.Contains(gotTemplate, "areas()") {
		t.Errorf("template = %q", gotTemplate)
	}
	want := []struct{ ID, Name string }{
		{"bedroom", "Bedroom"},
		{"kitchen", "Kitchen"},
		{"living_room", "Living Room"},
	}
	if len(areas) != len(want) {
		t.Fatalf("areas = %v", areas)
	}
	for i, w := range want {
		if areas[i].ID != w.ID || areas[i].Name != w.Name {
			t.Errorf("areas[%d] = %+v, want %+v", i, areas[i], w)
		}
	}
}

func TestAreasRejectsUnexpectedLine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("bad line without tab\n"))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	if _, err := c.Areas(context.Background()); err == nil {
		t.Fatal("Areas succeeded, want error")
	}
}

func TestExposedEntities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/template" {
			var body struct {
				Template string `json:"template"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode template request: %v", err)
			}
			if !strings.Contains(body.Template, "state_attr") || !strings.Contains(body.Template, "area_name") {
				t.Errorf("template = %q", body.Template)
			}
			_, _ = w.Write([]byte("light.kitchen\tLuz cocina\tCocina\ntodo.shopping_list\tLista de compras\t\n"))
			return
		}
		if r.URL.Path != "/api/websocket" {
			t.Errorf("path = %q", r.URL.Path)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")

		ctx := r.Context()
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_required","ha_version":"2026.11.3"}`)); err != nil {
			t.Errorf("write auth_required: %v", err)
			return
		}
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Errorf("read auth: %v", err)
			return
		}
		var auth struct {
			Type        string `json:"type"`
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal(data, &auth); err != nil {
			t.Errorf("decode auth: %v", err)
			return
		}
		if auth.Type != "auth" || auth.AccessToken != testToken {
			t.Errorf("auth = %+v", auth)
		}
		if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_ok","ha_version":"2026.11.3"}`)); err != nil {
			t.Errorf("write auth_ok: %v", err)
			return
		}
		_, data, err = conn.Read(ctx)
		if err != nil {
			t.Errorf("read command: %v", err)
			return
		}
		var cmd struct {
			ID   uint64 `json:"id"`
			Type string `json:"type"`
		}
		if err := json.Unmarshal(data, &cmd); err != nil {
			t.Errorf("decode command: %v", err)
			return
		}
		if cmd.Type != "homeassistant/expose_entity/list" {
			t.Errorf("command type = %q", cmd.Type)
		}
		result := map[string]any{
			"id":      cmd.ID,
			"type":    "result",
			"success": true,
			"result": map[string]any{
				"exposed_entities": map[string]any{
					"light.kitchen":      map[string]bool{"conversation": true, "cloud.alexa": false},
					"lock.front":         map[string]bool{"conversation": false, "cloud.alexa": true},
					"todo.shopping_list": map[string]bool{"conversation": true},
				},
			},
		}
		payload, _ := json.Marshal(result)
		if err := conn.Write(ctx, websocket.MessageText, payload); err != nil {
			t.Errorf("write result: %v", err)
		}
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	entities, err := c.ExposedEntities(context.Background())
	if err != nil {
		t.Fatalf("ExposedEntities: %v", err)
	}
	want := []struct{ ID, Domain, FriendlyName, Area string }{
		{"light.kitchen", "light", "Luz cocina", "Cocina"},
		{"todo.shopping_list", "todo", "Lista de compras", ""},
	}
	if len(entities) != len(want) {
		t.Fatalf("entities = %+v", entities)
	}
	for i, w := range want {
		if entities[i].ID != w.ID || entities[i].Domain != w.Domain || entities[i].FriendlyName != w.FriendlyName || entities[i].Area != w.Area {
			t.Errorf("entities[%d] = %+v, want %+v", i, entities[i], w)
		}
	}
}

func TestExposedEntitiesAuthInvalid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_required"}`))
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_invalid","message":"Invalid password"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL)
	_, err := c.ExposedEntities(context.Background())
	if err == nil {
		t.Fatal("ExposedEntities succeeded, want error")
	}
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("error contains token: %v", err)
	}
}

func TestWebSocketURL(t *testing.T) {
	tests := []struct {
		base string
		want string
	}{
		{"http://127.0.0.1:8123", "ws://127.0.0.1:8123/api/websocket"},
		{"https://home.example/base", "wss://home.example/base/api/websocket"},
	}
	for _, tc := range tests {
		c, err := New(config.HomeAssistant{URL: tc.base, Token: "t", TimeoutSeconds: 1, WebSocketTimeoutSeconds: 1})
		if err != nil {
			t.Fatalf("New(%s): %v", tc.base, err)
		}
		if got := c.websocketURL(); got != tc.want {
			t.Errorf("websocketURL(%s) = %s, want %s", tc.base, got, tc.want)
		}
	}
}
