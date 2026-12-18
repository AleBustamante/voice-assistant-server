//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// haImage is the pinned Home Assistant container image used by the suite.
const haImage = "ghcr.io/home-assistant/home-assistant:stable@sha256:24e541ddae5818bf8eb27898b9ba00d0c344a655aa5097e9e9bd4b19356be847"

// homeAssistant is a Home Assistant demo instance running in Docker.
type homeAssistant struct {
	dir      string
	name     string
	baseURL  string
	token    string
	logPath  string
	logFile  *os.File
	cmd      *exec.Cmd
	done     chan struct{}
	waitErr  error
	client   *http.Client
	stopOnce sync.Once

	lightID   string
	switchID  string
	areaID    string
	areaCount int
}

func startHomeAssistant(root string, startupTimeout time.Duration) (*homeAssistant, error) {
	if err := checkDocker(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "va-integration-ha-")
	if err != nil {
		return nil, fmt.Errorf("create Home Assistant temp dir: %w", err)
	}
	h := &homeAssistant{
		dir:    dir,
		name:   fmt.Sprintf("va-it-ha-%d-%d", os.Getpid(), time.Now().UnixNano()),
		done:   make(chan struct{}),
		client: &http.Client{Timeout: 10 * time.Second},
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			h.cleanup()
		}
	}()

	configDir := filepath.Join(dir, "config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, fmt.Errorf("create Home Assistant config dir: %w", err)
	}
	srcConfig := filepath.Join(root, "tests", "integration", "testdata", "homeassistant", "configuration.yaml")
	data, err := os.ReadFile(srcConfig)
	if err != nil {
		return nil, fmt.Errorf("read Home Assistant fixture config: %w", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "configuration.yaml"), data, 0o600); err != nil {
		return nil, fmt.Errorf("write Home Assistant config: %w", err)
	}

	port, err := freePort()
	if err != nil {
		return nil, err
	}
	h.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)

	h.logPath = filepath.Join(dir, "homeassistant.log")
	h.logFile, err = os.Create(h.logPath)
	if err != nil {
		return nil, fmt.Errorf("create Home Assistant log: %w", err)
	}

	h.cmd = exec.Command("docker", "run", "--rm", "--name", h.name,
		"-p", fmt.Sprintf("127.0.0.1:%d:8123", port),
		"-v", configDir+":/config",
		"-e", "TZ=UTC",
		haImage,
	)
	h.cmd.Stdout = h.logFile
	h.cmd.Stderr = h.logFile
	if err := h.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Home Assistant container: %w", err)
	}
	go func() {
		h.waitErr = h.cmd.Wait()
		close(h.done)
	}()

	if err := h.waitHTTPReady(startupTimeout); err != nil {
		return nil, err
	}
	if err := h.bootstrap(startupTimeout); err != nil {
		return nil, err
	}
	if err := h.configureFixture(startupTimeout); err != nil {
		return nil, err
	}
	cleanupOnErr = false
	return h, nil
}

func checkDocker() error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("docker is not installed: %w", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		return fmt.Errorf("Docker daemon is not available: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("docker", "image", "inspect", haImage).CombinedOutput(); err != nil {
		return fmt.Errorf("Home Assistant image %s is not present locally; pull it with `docker pull %s`: %s",
			haImage, haImage, strings.TrimSpace(string(out)))
	}
	return nil
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("allocate loopback port: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		return 0, fmt.Errorf("close temporary listener: %w", err)
	}
	return port, nil
}

func (h *homeAssistant) cleanup() {
	h.stop()
	if h.logFile != nil {
		_ = h.logFile.Close()
		h.logFile = nil
	}
	_ = os.RemoveAll(h.dir)
}

func (h *homeAssistant) stop() {
	h.stopOnce.Do(func() {
		_ = exec.Command("docker", "stop", "-t", "10", h.name).Run()
		_ = exec.Command("docker", "rm", "-f", h.name).Run()
		if h.cmd != nil && h.cmd.Process != nil {
			select {
			case <-h.done:
			case <-time.After(15 * time.Second):
				_ = h.cmd.Process.Kill()
				<-h.done
			}
		}
	})
}

func (h *homeAssistant) waitHTTPReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		select {
		case <-h.done:
			return fmt.Errorf("Home Assistant container exited before ready: %v\n%s", h.waitErr, tailFile(h.logPath, 60))
		default:
		}
		req, err := http.NewRequest(http.MethodGet, h.baseURL+"/api/onboarding", nil)
		if err != nil {
			return err
		}
		resp, err := h.client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("onboarding status returned HTTP %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Home Assistant not ready within %s: %v\n%s", timeout, lastErr, tailFile(h.logPath, 60))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (h *homeAssistant) bootstrap(startupTimeout time.Duration) error {
	clientID := h.baseURL + "/"
	userBody := map[string]string{
		"name":      "Integration Test",
		"username":  "integration",
		"password":  "integration-test-password-123",
		"client_id": clientID,
		"language":  "en",
	}
	var userResp struct {
		AuthCode string `json:"auth_code"`
	}
	if err := h.postJSONNoAuth("/api/onboarding/users", userBody, &userResp); err != nil {
		return fmt.Errorf("onboarding user: %w", err)
	}
	if userResp.AuthCode == "" {
		return fmt.Errorf("onboarding user returned no auth code")
	}

	form := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {userResp.AuthCode},
		"client_id":  {clientID},
	}
	req, err := http.NewRequest(http.MethodPost, h.baseURL+"/auth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("exchange auth code: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if err != nil {
		return fmt.Errorf("read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("token exchange returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return fmt.Errorf("decode token response: %w", err)
	}
	if tokenResp.AccessToken == "" {
		return fmt.Errorf("token response has no access token")
	}

	conn, err := dialHAWebSocket(h.baseURL, tokenResp.AccessToken)
	if err != nil {
		return err
	}
	defer conn.close()

	result, err := conn.call("auth/long_lived_access_token", map[string]any{
		"client_name": "integration-test",
		"lifespan":    365,
	})
	if err != nil {
		return err
	}
	var longLived string
	if err := json.Unmarshal(result, &longLived); err != nil {
		return fmt.Errorf("decode long-lived token: %w", err)
	}
	if longLived == "" {
		return fmt.Errorf("long-lived token is empty")
	}
	h.token = longLived
	_ = startupTimeout
	return nil
}

func (h *homeAssistant) configureFixture(startupTimeout time.Duration) error {
	// Wait for the demo light and switch states to appear.
	deadline := time.Now().Add(startupTimeout)
	var states map[string]string
	for {
		st, err := h.fetchStates()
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

	conn, err := dialHAWebSocket(h.baseURL, h.token)
	if err != nil {
		return err
	}
	defer conn.close()

	// Create the Sala area if it does not exist, then read the final list.
	areaID, areaCount, err := ensureArea(conn, "Sala")
	if err != nil {
		return err
	}
	h.areaCount = areaCount
	h.areaID = areaID

	for _, id := range []string{lightID, switchID} {
		if err := assignArea(conn, id, areaID); err != nil {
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
		if err := renameEntity(conn, id, fixtureNames[id]); err != nil {
			return fmt.Errorf("rename %s: %w", id, err)
		}
		if err := h.waitFriendlyName(id, fixtureNames[id], 10*time.Second); err != nil {
			return err
		}
	}

	// Expose nothing, then expose only the fixture light and switch.
	if _, err := conn.call("homeassistant/expose_entity", map[string]any{
		"entity_ids":    allIDs,
		"assistants":    []string{"conversation"},
		"should_expose": false,
	}); err != nil {
		return fmt.Errorf("hide all entities from conversation: %w", err)
	}
	if _, err := conn.call("homeassistant/expose_entity", map[string]any{
		"entity_ids":    []string{lightID, switchID},
		"assistants":    []string{"conversation"},
		"should_expose": true,
	}); err != nil {
		return fmt.Errorf("expose fixture entities: %w", err)
	}

	result, err := conn.call("homeassistant/expose_entity/list", nil)
	if err != nil {
		return err
	}
	var exposed struct {
		ExposedEntities map[string]map[string]bool `json:"exposed_entities"`
	}
	if err := json.Unmarshal(result, &exposed); err != nil {
		return fmt.Errorf("decode expose_entity/list result: %w", err)
	}
	conversationIDs := make([]string, 0, 2)
	for id, assistants := range exposed.ExposedEntities {
		if assistants["conversation"] {
			conversationIDs = append(conversationIDs, id)
		}
	}
	sort.Strings(conversationIDs)
	if len(conversationIDs) != 2 || conversationIDs[0] != lightID || conversationIDs[1] != switchID {
		return fmt.Errorf("conversation exposure is %v, want [%s %s]", conversationIDs, lightID, switchID)
	}
	if _, err := conn.call("config/area_registry/list", nil); err != nil {
		return err
	}
	for _, id := range []string{lightID, switchID} {
		if _, err := h.fetchState(id); err != nil {
			return fmt.Errorf("read fixture state %s: %w", id, err)
		}
	}
	return nil
}

// renameEntity sets the friendly name of an entity. Entities with
// has_entity_name take their name from the device, and setting the entity
// name would append it to the device name, so prefer the device name.
func renameEntity(conn *haWSClient, entityID, name string) error {
	result, err := conn.call("config/entity_registry/get", map[string]any{"entity_id": entityID})
	if err != nil {
		return err
	}
	var entry struct {
		DeviceID string `json:"device_id"`
	}
	if err := json.Unmarshal(result, &entry); err != nil {
		return fmt.Errorf("decode entity registry entry: %w", err)
	}
	if entry.DeviceID != "" {
		_, err := conn.call("config/device_registry/update", map[string]any{
			"device_id":    entry.DeviceID,
			"name_by_user": name,
		})
		return err
	}
	_, err = conn.call("config/entity_registry/update", map[string]any{
		"entity_id": entityID,
		"name":      name,
	})
	return err
}

func ensureArea(conn *haWSClient, name string) (string, int, error) {
	areas, err := listAreas(conn)
	if err != nil {
		return "", 0, err
	}
	for _, a := range areas {
		if a.Name == name {
			return a.AreaID, len(areas), nil
		}
	}
	result, err := conn.call("config/area_registry/create", map[string]any{"name": name})
	if err != nil {
		return "", 0, fmt.Errorf("create area %q: %w", name, err)
	}
	var created struct {
		AreaID string `json:"area_id"`
	}
	if err := json.Unmarshal(result, &created); err != nil {
		return "", 0, fmt.Errorf("decode area create result: %w", err)
	}
	areas, err = listAreas(conn)
	if err != nil {
		return "", 0, err
	}
	return created.AreaID, len(areas), nil
}

// assignArea sets the area on the entity when it has its own name, or on its
// device when the entity belongs to a device.
func assignArea(conn *haWSClient, entityID, areaID string) error {
	result, err := conn.call("config/entity_registry/get", map[string]any{"entity_id": entityID})
	if err != nil {
		return err
	}
	var entry struct {
		DeviceID string `json:"device_id"`
	}
	if err := json.Unmarshal(result, &entry); err != nil {
		return fmt.Errorf("decode entity registry entry: %w", err)
	}
	if entry.DeviceID != "" {
		_, err := conn.call("config/device_registry/update", map[string]any{
			"device_id": entry.DeviceID,
			"area_id":   areaID,
		})
		return err
	}
	_, err = conn.call("config/entity_registry/update", map[string]any{
		"entity_id": entityID,
		"area_id":   areaID,
	})
	return err
}

type haArea struct {
	AreaID string `json:"area_id"`
	Name   string `json:"name"`
}

func listAreas(conn *haWSClient) ([]haArea, error) {
	result, err := conn.call("config/area_registry/list", nil)
	if err != nil {
		return nil, err
	}
	var areas []haArea
	if err := json.Unmarshal(result, &areas); err != nil {
		return nil, fmt.Errorf("decode area list: %w", err)
	}
	return areas, nil
}

type haWSClient struct {
	conn   *websocket.Conn
	nextID int
}

func (c *haWSClient) close() {
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
}

func (c *haWSClient) call(command string, payload map[string]any) (json.RawMessage, error) {
	c.nextID++
	return haWSCall(c.conn, c.nextID, command, payload)
}

func dialHAWebSocket(baseURL, accessToken string) (*haWSClient, error) {
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/api/websocket"
	if strings.HasPrefix(baseURL, "https://") {
		wsURL = "wss" + strings.TrimPrefix(baseURL, "https") + "/api/websocket"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("connect to Home Assistant websocket: %w", err)
	}
	msg, err := readHAWS(ctx, conn)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, err
	}
	if msg.Type != "auth_required" {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, fmt.Errorf("Home Assistant websocket: got %q, want auth_required", msg.Type)
	}
	if err := writeHAWS(ctx, conn, map[string]any{"type": "auth", "access_token": accessToken}); err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, err
	}
	msg, err = readHAWS(ctx, conn)
	if err != nil {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, err
	}
	if msg.Type == "auth_invalid" {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, fmt.Errorf("Home Assistant websocket authentication failed: %s", msg.Message)
	}
	if msg.Type != "auth_ok" {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return nil, fmt.Errorf("Home Assistant websocket: got %q, want auth_ok", msg.Type)
	}
	return &haWSClient{conn: conn}, nil
}

type haWSMessage struct {
	Type    string          `json:"type"`
	ID      int             `json:"id"`
	Success bool            `json:"success"`
	Result  json.RawMessage `json:"result"`
	Message string          `json:"message"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func readHAWS(ctx context.Context, conn *websocket.Conn) (haWSMessage, error) {
	_, data, err := conn.Read(ctx)
	if err != nil {
		return haWSMessage{}, fmt.Errorf("read Home Assistant websocket: %w", err)
	}
	var msg haWSMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return haWSMessage{}, fmt.Errorf("decode Home Assistant websocket message: %w", err)
	}
	return msg, nil
}

func writeHAWS(ctx context.Context, conn *websocket.Conn, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode Home Assistant websocket message: %w", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		return fmt.Errorf("write Home Assistant websocket: %w", err)
	}
	return nil
}

func haWSCall(conn *websocket.Conn, id int, command string, payload map[string]any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	msg := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		msg[k] = v
	}
	msg["id"] = id
	msg["type"] = command
	if err := writeHAWS(ctx, conn, msg); err != nil {
		return nil, err
	}
	for {
		reply, err := readHAWS(ctx, conn)
		if err != nil {
			return nil, err
		}
		if reply.Type != "result" || reply.ID != id {
			continue
		}
		if !reply.Success {
			if reply.Error != nil {
				return nil, fmt.Errorf("Home Assistant websocket %s failed: %s: %s", command, reply.Error.Code, reply.Error.Message)
			}
			return nil, fmt.Errorf("Home Assistant websocket %s failed: %s", command, reply.Message)
		}
		return reply.Result, nil
	}
}

func (h *homeAssistant) postJSONNoAuth(path string, payload any, out any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, h.baseURL+path, bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func (h *homeAssistant) apiRequest(method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, h.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+h.token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func (h *homeAssistant) fetchStates() (map[string]string, error) {
	var states []struct {
		EntityID string `json:"entity_id"`
		State    string `json:"state"`
	}
	if err := h.apiRequest(http.MethodGet, "/api/states", nil, &states); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(states))
	for _, s := range states {
		out[s.EntityID] = s.State
	}
	return out, nil
}

func (h *homeAssistant) fetchState(entityID string) (string, error) {
	var st struct {
		State string `json:"state"`
	}
	if err := h.apiRequest(http.MethodGet, "/api/states/"+entityID, nil, &st); err != nil {
		return "", err
	}
	return st.State, nil
}

func (h *homeAssistant) fetchFriendlyName(entityID string) (string, error) {
	var st struct {
		Attributes struct {
			FriendlyName string `json:"friendly_name"`
		} `json:"attributes"`
	}
	if err := h.apiRequest(http.MethodGet, "/api/states/"+entityID, nil, &st); err != nil {
		return "", err
	}
	return st.Attributes.FriendlyName, nil
}

func (h *homeAssistant) waitFriendlyName(entityID, want string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	var lastErr error
	for {
		got, err := h.fetchFriendlyName(entityID)
		if err == nil {
			last = got
			if got == want {
				return nil
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("friendly name of %s = %q (%v), want %q", entityID, last, lastErr, want)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (h *homeAssistant) callService(domain, service, entityID string) error {
	return h.apiRequest(http.MethodPost, "/api/services/"+domain+"/"+service, map[string]any{
		"entity_id": entityID,
	}, nil)
}

func tailFile(path string, lines int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("(cannot read log %s: %v)", path, err)
	}
	parts := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return strings.Join(parts, "\n")
}
