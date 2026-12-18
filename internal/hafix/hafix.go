// Package hafix runs and configures a local Home Assistant demo instance in
// Docker for the integration tests and the live demo. It talks only to
// 127.0.0.1 and never writes audio or credentials to the repository.
package hafix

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

// Image is the pinned Home Assistant container image.
const Image = "ghcr.io/home-assistant/home-assistant:stable@sha256:24e541ddae5818bf8eb27898b9ba00d0c344a655aa5097e9e9bd4b19356be847"

// Instance is a Home Assistant demo instance running in Docker.
type Instance struct {
	Dir        string
	Name       string
	BaseURL    string
	Token      string
	LogPath    string
	Persistent bool

	logFile  *os.File
	cmd      *exec.Cmd
	done     chan struct{}
	waitErr  error
	client   *http.Client
	stopOnce sync.Once
}

// CheckDocker verifies that Docker is installed and running. When requireImage
// is true it also verifies that the pinned image is present locally.
func CheckDocker(requireImage bool) error {
	if _, err := exec.LookPath("docker"); err != nil {
		return fmt.Errorf("docker is not installed: %w", err)
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		return fmt.Errorf("Docker daemon is not available: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if requireImage {
		if out, err := exec.Command("docker", "image", "inspect", Image).CombinedOutput(); err != nil {
			return fmt.Errorf("Home Assistant image %s is not present locally; pull it with `docker pull %s`: %s",
				Image, Image, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// PullImage pulls the pinned Home Assistant image.
func PullImage() error {
	out, err := exec.Command("docker", "pull", Image).CombinedOutput()
	if err != nil {
		return fmt.Errorf("pull Home Assistant image %s: %v: %s", Image, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// FreePort returns an unused loopback TCP port.
func FreePort() (int, error) {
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

// StartEphemeral starts a temporary foreground container in a new temp dir.
func StartEphemeral(configYAMLPath string, startupTimeout time.Duration) (*Instance, error) {
	if err := CheckDocker(true); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "va-integration-ha-")
	if err != nil {
		return nil, fmt.Errorf("create Home Assistant temp dir: %w", err)
	}
	h := &Instance{
		Dir:    dir,
		Name:   fmt.Sprintf("va-it-ha-%d-%d", os.Getpid(), time.Now().UnixNano()),
		done:   make(chan struct{}),
		client: &http.Client{Timeout: 10 * time.Second},
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			h.Cleanup()
		}
	}()

	configDir := filepath.Join(dir, "config")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, fmt.Errorf("create Home Assistant config dir: %w", err)
	}
	if err := writeConfig(configYAMLPath, configDir); err != nil {
		return nil, err
	}
	port, err := FreePort()
	if err != nil {
		return nil, err
	}
	h.BaseURL = fmt.Sprintf("http://127.0.0.1:%d", port)

	h.LogPath = filepath.Join(dir, "homeassistant.log")
	h.logFile, err = os.Create(h.LogPath)
	if err != nil {
		return nil, fmt.Errorf("create Home Assistant log: %w", err)
	}

	h.cmd = exec.Command("docker", "run", "--rm", "--name", h.Name,
		"-p", fmt.Sprintf("127.0.0.1:%d:8123", port),
		"-v", configDir+":/config",
		"-e", "TZ=UTC",
		Image,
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

	if err := h.WaitHTTPReady(startupTimeout); err != nil {
		return nil, err
	}
	cleanupOnErr = false
	return h, nil
}

// PersistentOptions configures the persistent demo Home Assistant instance.
type PersistentOptions struct {
	ConfigDir      string
	ConfigYAMLPath string
	ContainerName  string
	Port           int
	StartupTimeout time.Duration
}

// EnsurePersistent starts or reuses a detached container that stays running
// after the server exits.
func EnsurePersistent(opts PersistentOptions) (*Instance, error) {
	if err := CheckDocker(false); err != nil {
		return nil, err
	}
	if opts.Port <= 0 {
		return nil, fmt.Errorf("persistent Home Assistant port must be greater than zero")
	}
	if opts.ContainerName == "" {
		opts.ContainerName = "voice-assistant-demo-ha"
	}
	absConfig, err := filepath.Abs(opts.ConfigDir)
	if err != nil {
		return nil, fmt.Errorf("resolve Home Assistant config dir: %w", err)
	}
	if err := os.MkdirAll(absConfig, 0o700); err != nil {
		return nil, fmt.Errorf("create Home Assistant config dir: %w", err)
	}
	if err := writeConfig(opts.ConfigYAMLPath, absConfig); err != nil {
		return nil, err
	}

	h := &Instance{
		Dir:        filepath.Dir(absConfig),
		Name:       opts.ContainerName,
		BaseURL:    fmt.Sprintf("http://127.0.0.1:%d", opts.Port),
		Persistent: true,
		client:     &http.Client{Timeout: 10 * time.Second},
	}

	running, exists, err := containerRunning(h.Name)
	if err != nil {
		return nil, err
	}
	switch {
	case exists && running:
		// Reuse the running container.
	case exists:
		if out, err := exec.Command("docker", "start", h.Name).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("start Home Assistant container %s: %v: %s", h.Name, err, strings.TrimSpace(string(out)))
		}
	default:
		out, err := exec.Command("docker", "run", "-d", "--name", h.Name,
			"-p", fmt.Sprintf("127.0.0.1:%d:8123", opts.Port),
			"-v", absConfig+":/config",
			"-e", "TZ=UTC",
			Image,
		).CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("start Home Assistant container %s: %v: %s", h.Name, err, strings.TrimSpace(string(out)))
		}
	}

	if err := h.WaitHTTPReady(opts.StartupTimeout); err != nil {
		return nil, err
	}
	return h, nil
}

func writeConfig(srcPath, configDir string) error {
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("read Home Assistant fixture config: %w", err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "configuration.yaml"), data, 0o600); err != nil {
		return fmt.Errorf("write Home Assistant config: %w", err)
	}
	return nil
}

func containerRunning(name string) (running, exists bool, err error) {
	// Docker is already verified; a failed inspect means the container does not exist.
	out, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", name).Output()
	if err != nil {
		return false, false, nil
	}
	return strings.TrimSpace(string(out)) == "true", true, nil
}

// Cleanup stops the container, closes the log, and removes the temp dir.
func (h *Instance) Cleanup() {
	h.Stop()
	if h.logFile != nil {
		_ = h.logFile.Close()
		h.logFile = nil
	}
	if !h.Persistent && h.Dir != "" {
		_ = os.RemoveAll(h.Dir)
	}
}

// Stop stops and removes the container. It is safe to call more than once.
func (h *Instance) Stop() {
	h.stopOnce.Do(func() {
		if h.Name == "" {
			return
		}
		_ = exec.Command("docker", "stop", "-t", "10", h.Name).Run()
		_ = exec.Command("docker", "rm", "-f", h.Name).Run()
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

// WaitHTTPReady waits until the Home Assistant API is reachable.
func (h *Instance) WaitHTTPReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if h.done != nil {
			select {
			case <-h.done:
				return fmt.Errorf("Home Assistant container exited before ready: %v\n%s", h.waitErr, h.logTail(60))
			default:
			}
		}
		// /api/ answers 401 once the API is up. The onboarding endpoints are
		// only registered while onboarding is incomplete, so they return 404
		// on a reused instance that is already onboarded.
		req, err := http.NewRequest(http.MethodGet, h.BaseURL+"/api/", nil)
		if err != nil {
			return err
		}
		resp, err := h.client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("API answered HTTP %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Home Assistant not ready within %s: %v\n%s", timeout, lastErr, h.logTail(60))
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func (h *Instance) logTail(lines int) string {
	if h.LogPath != "" {
		return TailFile(h.LogPath, lines)
	}
	out, err := exec.Command("docker", "logs", "--tail", fmt.Sprintf("%d", lines), h.Name).CombinedOutput()
	if err != nil {
		return fmt.Sprintf("(cannot read container logs: %v)", err)
	}
	return strings.TrimSpace(string(out))
}

// OnboardingUserDone reports whether the onboarding user step is complete.
func (h *Instance) OnboardingUserDone() (bool, error) {
	req, err := http.NewRequest(http.MethodGet, h.BaseURL+"/api/onboarding", nil)
	if err != nil {
		return false, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("request onboarding status: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return false, fmt.Errorf("read onboarding status: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		// Home Assistant hides the onboarding views once all steps are done.
		return true, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("onboarding status returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var steps []struct {
		Step string `json:"step"`
		Done bool   `json:"done"`
	}
	if err := json.Unmarshal(body, &steps); err != nil {
		return false, fmt.Errorf("decode onboarding status: %w", err)
	}
	for _, s := range steps {
		if s.Step == "user" {
			return s.Done, nil
		}
	}
	return false, nil
}

// OnboardingStatus returns the onboarding steps and whether each is done.
func (h *Instance) OnboardingStatus() (map[string]bool, error) {
	req, err := http.NewRequest(http.MethodGet, h.BaseURL+"/api/onboarding", nil)
	if err != nil {
		return nil, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request onboarding status: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("read onboarding status: %w", err)
	}
	if resp.StatusCode == http.StatusNotFound {
		// Home Assistant hides the onboarding views once all steps are done.
		return map[string]bool{"user": true, "core_config": true, "analytics": true, "integration": true}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("onboarding status returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var steps []struct {
		Step string `json:"step"`
		Done bool   `json:"done"`
	}
	if err := json.Unmarshal(body, &steps); err != nil {
		return nil, fmt.Errorf("decode onboarding status: %w", err)
	}
	out := make(map[string]bool, len(steps))
	for _, s := range steps {
		out[s.Step] = s.Done
	}
	return out, nil
}

// CompleteOnboarding finishes the onboarding steps that need an authenticated
// user. The access token must come from a login or authorization code so the
// integration step can find the user's credentials.
func (h *Instance) CompleteOnboarding(accessToken string) error {
	steps, err := h.OnboardingStatus()
	if err != nil {
		return err
	}
	if steps["core_config"] && steps["analytics"] && steps["integration"] {
		return nil
	}
	post := func(path string, payload any) error {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		req, err := http.NewRequest(http.MethodPost, h.BaseURL+path, bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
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
			return fmt.Errorf("onboarding %s returned HTTP %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return nil
	}
	if !steps["core_config"] {
		if err := post("/api/onboarding/core_config", map[string]any{}); err != nil {
			return err
		}
	}
	if !steps["analytics"] {
		if err := post("/api/onboarding/analytics", map[string]any{}); err != nil {
			return err
		}
	}
	if !steps["integration"] {
		base := strings.TrimRight(h.BaseURL, "/")
		if err := post("/api/onboarding/integration", map[string]string{
			"client_id":    base + "/",
			"redirect_uri": base + "/?auth_callback=1",
		}); err != nil {
			return err
		}
	}
	return nil
}

// Bootstrap creates the first administrator, exchanges the auth code, and
// creates a long-lived access token stored in h.Token.
func (h *Instance) Bootstrap(displayName, username, password string, lifespanDays int) error {
	clientID := h.BaseURL + "/"
	userBody := map[string]string{
		"name":      displayName,
		"username":  username,
		"password":  password,
		"client_id": clientID,
		"language":  "en",
	}
	var userResp struct {
		AuthCode string `json:"auth_code"`
	}
	if err := h.PostJSONNoAuth("/api/onboarding/users", userBody, &userResp); err != nil {
		return fmt.Errorf("onboarding user: %w", err)
	}
	if userResp.AuthCode == "" {
		return fmt.Errorf("onboarding user returned no auth code")
	}
	accessToken, err := h.exchangeAuthCode(userResp.AuthCode, clientID)
	if err != nil {
		return err
	}
	token, err := h.CreateLongLivedToken(accessToken, "voice-assistant", lifespanDays)
	if err != nil {
		return err
	}
	if err := h.CompleteOnboarding(accessToken); err != nil {
		return err
	}
	h.Token = token
	return nil
}

// Login signs in with an existing user and returns a short-lived access token.
func (h *Instance) Login(username, password string) (string, error) {
	clientID := h.BaseURL + "/"
	var flow struct {
		FlowID string `json:"flow_id"`
		Type   string `json:"type"`
	}
	if err := h.PostJSONNoAuth("/auth/login_flow", map[string]any{
		"client_id":    clientID,
		"handler":      []any{"homeassistant", nil},
		"redirect_uri": clientID,
	}, &flow); err != nil {
		return "", fmt.Errorf("start login flow: %w", err)
	}
	if flow.FlowID == "" {
		return "", fmt.Errorf("start login flow returned no flow id")
	}
	var step struct {
		Type   string `json:"type"`
		Result string `json:"result"`
	}
	if err := h.PostJSONNoAuth("/auth/login_flow/"+flow.FlowID, map[string]any{
		"username":  username,
		"password":  password,
		"client_id": clientID,
	}, &step); err != nil {
		return "", fmt.Errorf("submit login: %w", err)
	}
	if step.Type != "create_entry" || step.Result == "" {
		return "", fmt.Errorf("login failed for user %q", username)
	}
	return h.exchangeAuthCode(step.Result, clientID)
}

func (h *Instance) exchangeAuthCode(code, clientID string) (string, error) {
	form := url.Values{
		"grant_type": {"authorization_code"},
		"code":       {code},
		"client_id":  {clientID},
	}
	req, err := http.NewRequest(http.MethodPost, h.BaseURL+"/auth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := h.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("exchange auth code: %w", err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if err != nil {
		return "", fmt.Errorf("read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token exchange returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var tokenResp struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", fmt.Errorf("decode token response: %w", err)
	}
	if tokenResp.AccessToken == "" {
		return "", fmt.Errorf("token response has no access token")
	}
	return tokenResp.AccessToken, nil
}

// CreateLongLivedToken creates a long-lived access token with an access token.
func (h *Instance) CreateLongLivedToken(accessToken, clientName string, lifespanDays int) (string, error) {
	conn, err := DialWS(h.BaseURL, accessToken)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	result, err := conn.Call("auth/long_lived_access_token", map[string]any{
		"client_name": clientName,
		"lifespan":    lifespanDays,
	})
	if err != nil {
		return "", err
	}
	var token string
	if err := json.Unmarshal(result, &token); err != nil {
		return "", fmt.Errorf("decode long-lived token: %w", err)
	}
	if token == "" {
		return "", fmt.Errorf("long-lived token is empty")
	}
	return token, nil
}

// TokenValid checks the current token against the API.
func (h *Instance) TokenValid() bool {
	if h.Token == "" {
		return false
	}
	var out any
	return h.APIRequest(http.MethodGet, "/api/", nil, &out) == nil
}

// PostJSONNoAuth sends a JSON POST without an access token.
func (h *Instance) PostJSONNoAuth(path string, payload any, out any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, h.BaseURL+path, bytes.NewReader(data))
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

// APIRequest sends an authenticated REST request.
func (h *Instance) APIRequest(method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, h.BaseURL+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+h.Token)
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

// FetchStates returns the current state string of every entity.
func (h *Instance) FetchStates() (map[string]string, error) {
	var states []struct {
		EntityID string `json:"entity_id"`
		State    string `json:"state"`
	}
	if err := h.APIRequest(http.MethodGet, "/api/states", nil, &states); err != nil {
		return nil, err
	}
	out := make(map[string]string, len(states))
	for _, s := range states {
		out[s.EntityID] = s.State
	}
	return out, nil
}

// FetchState returns the current state string of one entity.
func (h *Instance) FetchState(entityID string) (string, error) {
	var st struct {
		State string `json:"state"`
	}
	if err := h.APIRequest(http.MethodGet, "/api/states/"+entityID, nil, &st); err != nil {
		return "", err
	}
	return st.State, nil
}

// FetchStateAttributes returns the attribute map of one entity.
func (h *Instance) FetchStateAttributes(entityID string) (map[string]any, error) {
	var st struct {
		Attributes map[string]any `json:"attributes"`
	}
	if err := h.APIRequest(http.MethodGet, "/api/states/"+entityID, nil, &st); err != nil {
		return nil, err
	}
	return st.Attributes, nil
}

// FetchFriendlyName returns the friendly name of one entity.
func (h *Instance) FetchFriendlyName(entityID string) (string, error) {
	attrs, err := h.FetchStateAttributes(entityID)
	if err != nil {
		return "", err
	}
	name, _ := attrs["friendly_name"].(string)
	return name, nil
}

// WaitFriendlyName waits until an entity reports the wanted friendly name.
func (h *Instance) WaitFriendlyName(entityID, want string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	var lastErr error
	for {
		got, err := h.FetchFriendlyName(entityID)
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

// CallService calls one Home Assistant service for an entity.
func (h *Instance) CallService(domain, service, entityID string, data map[string]any) error {
	payload := map[string]any{"entity_id": entityID}
	for k, v := range data {
		payload[k] = v
	}
	return h.APIRequest(http.MethodPost, "/api/services/"+domain+"/"+service, payload, nil)
}

// WSClient is an authenticated Home Assistant WebSocket client.
type WSClient struct {
	conn   *websocket.Conn
	nextID int
}

// DialWS opens an authenticated WebSocket connection to Home Assistant.
func DialWS(baseURL, accessToken string) (*WSClient, error) {
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/api/websocket"
	if strings.HasPrefix(baseURL, "https://") {
		wsURL = "wss" + strings.TrimPrefix(baseURL, "https")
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
	return &WSClient{conn: conn}, nil
}

// Close closes the WebSocket connection.
func (c *WSClient) Close() {
	_ = c.conn.Close(websocket.StatusNormalClosure, "")
}

// Call runs one WebSocket command and returns its result.
func (c *WSClient) Call(command string, payload map[string]any) (json.RawMessage, error) {
	c.nextID++
	return haWSCall(c.conn, c.nextID, command, payload)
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

// Area is one Home Assistant area registry entry.
type Area struct {
	AreaID string `json:"area_id"`
	Name   string `json:"name"`
}

// ListAreas lists the area registry.
func ListAreas(conn *WSClient) ([]Area, error) {
	result, err := conn.Call("config/area_registry/list", nil)
	if err != nil {
		return nil, err
	}
	var areas []Area
	if err := json.Unmarshal(result, &areas); err != nil {
		return nil, fmt.Errorf("decode area list: %w", err)
	}
	return areas, nil
}

// EnsureArea finds an area by name or creates it. It returns the area ID and
// the total area count.
func EnsureArea(conn *WSClient, name string) (string, int, error) {
	areas, err := ListAreas(conn)
	if err != nil {
		return "", 0, err
	}
	for _, a := range areas {
		if a.Name == name {
			return a.AreaID, len(areas), nil
		}
	}
	result, err := conn.Call("config/area_registry/create", map[string]any{"name": name})
	if err != nil {
		return "", 0, fmt.Errorf("create area %q: %w", name, err)
	}
	var created struct {
		AreaID string `json:"area_id"`
	}
	if err := json.Unmarshal(result, &created); err != nil {
		return "", 0, fmt.Errorf("decode area create result: %w", err)
	}
	areas, err = ListAreas(conn)
	if err != nil {
		return "", 0, err
	}
	return created.AreaID, len(areas), nil
}

// AssignArea sets the area on the entity or on its device.
func AssignArea(conn *WSClient, entityID, areaID string) error {
	result, err := conn.Call("config/entity_registry/get", map[string]any{"entity_id": entityID})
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
		_, err := conn.Call("config/device_registry/update", map[string]any{
			"device_id": entry.DeviceID,
			"area_id":   areaID,
		})
		return err
	}
	_, err = conn.Call("config/entity_registry/update", map[string]any{
		"entity_id": entityID,
		"area_id":   areaID,
	})
	return err
}

// RenameEntity sets the friendly name of an entity. Entities with
// has_entity_name take their name from the device, and setting the entity
// name would append it to the device name, so prefer the device name.
func RenameEntity(conn *WSClient, entityID, name string) error {
	result, err := conn.Call("config/entity_registry/get", map[string]any{"entity_id": entityID})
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
		_, err := conn.Call("config/device_registry/update", map[string]any{
			"device_id":    entry.DeviceID,
			"name_by_user": name,
		})
		return err
	}
	_, err = conn.Call("config/entity_registry/update", map[string]any{
		"entity_id": entityID,
		"name":      name,
	})
	return err
}

// ExposeEntities exposes or hides entities for the conversation assistant.
func ExposeEntities(conn *WSClient, ids []string, expose bool) error {
	_, err := conn.Call("homeassistant/expose_entity", map[string]any{
		"entity_ids":    ids,
		"assistants":    []string{"conversation"},
		"should_expose": expose,
	})
	return err
}

// ExposedConversation lists the entity IDs exposed to the conversation
// assistant, sorted.
func ExposedConversation(conn *WSClient) ([]string, error) {
	result, err := conn.Call("homeassistant/expose_entity/list", nil)
	if err != nil {
		return nil, err
	}
	var exposed struct {
		ExposedEntities map[string]map[string]bool `json:"exposed_entities"`
	}
	if err := json.Unmarshal(result, &exposed); err != nil {
		return nil, fmt.Errorf("decode expose_entity/list result: %w", err)
	}
	ids := make([]string, 0)
	for id, assistants := range exposed.ExposedEntities {
		if assistants["conversation"] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

// TailFile returns the last lines of a file.
func TailFile(path string, lines int) string {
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
