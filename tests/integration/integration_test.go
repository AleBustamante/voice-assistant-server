//go:build integration

package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type testHarness struct {
	root           string
	ha             *homeAssistant
	server         *serverProcess
	fixtures       map[string][]byte
	commandTimeout time.Duration
}

var suite *testHarness

func TestMain(m *testing.M) {
	code, err := runMain(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "integration setup:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runMain(m *testing.M) (int, error) {
	root, err := repoRoot()
	if err != nil {
		return 1, err
	}
	haTimeout, err := envDuration("VA_HA_STARTUP_TIMEOUT", 180*time.Second)
	if err != nil {
		return 1, err
	}
	serverTimeout, err := envDuration("VA_SERVER_STARTUP_TIMEOUT", 180*time.Second)
	if err != nil {
		return 1, err
	}
	commandTimeout, err := envDuration("VA_COMMAND_TIMEOUT", 120*time.Second)
	if err != nil {
		return 1, err
	}

	fixtures, err := loadAudioFixtures(filepath.Join(root, "tests", "integration", "testdata", "audio"))
	if err != nil {
		return 1, err
	}
	bin, err := checkServerPrerequisites(root)
	if err != nil {
		return 1, err
	}
	if err := checkDocker(); err != nil {
		return 1, err
	}

	ha, err := startHomeAssistant(root, haTimeout)
	if err != nil {
		return 1, err
	}
	defer ha.cleanup()

	server, err := startServer(root, bin, ha, serverTimeout)
	if err != nil {
		return 1, err
	}
	defer server.remove()
	defer server.kill()

	suite = &testHarness{
		root:           root,
		ha:             ha,
		server:         server,
		fixtures:       fixtures,
		commandTimeout: commandTimeout,
	}

	code := m.Run()

	server.stop()
	if err := suite.postChecks(); err != nil {
		fmt.Fprintln(os.Stderr, "integration checks:", err)
		if code == 0 {
			code = 1
		}
	}
	return code, nil
}

func repoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return "", fmt.Errorf("cannot find repository root from %s: %w", wd, err)
	}
	return root, nil
}

func envDuration(key string, def time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("environment variable %s must be a Go duration such as 120s: %w", key, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("environment variable %s must be greater than zero", key)
	}
	return d, nil
}

// postChecks inspects the captured server log and run directory after the
// tests finish. Logs stay in temporary files and are removed on cleanup.
func (s *testHarness) postChecks() error {
	var problems []string
	data, err := os.ReadFile(s.server.logPath)
	if err != nil {
		return fmt.Errorf("read captured server log: %w", err)
	}
	logText := string(data)
	if strings.Contains(logText, s.ha.token) {
		problems = append(problems, "server log contains the Home Assistant token")
	}
	lower := strings.ToLower(logText)
	for _, phrase := range fixtureTranscripts {
		if strings.Contains(lower, strings.ToLower(phrase)) {
			problems = append(problems, fmt.Sprintf("server log contains fixture transcript %q", phrase))
		}
	}

	entries, err := os.ReadDir(s.server.dir)
	if err != nil {
		return fmt.Errorf("read server run directory: %w", err)
	}
	for _, e := range entries {
		if e.Name() != "config.json" && e.Name() != "server.log" {
			problems = append(problems, "unexpected file in server run directory: "+e.Name())
		}
	}
	rootEntries, err := os.ReadDir(s.root)
	if err != nil {
		return fmt.Errorf("read repository root: %w", err)
	}
	for _, e := range rootEntries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext == ".pcm" || ext == ".wav" {
			problems = append(problems, "runtime audio file written to repository root: "+e.Name())
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	return nil
}

func TestTurnLightOnAndOff(t *testing.T) {
	resetLight(t, suite.ha, suite.ha.lightID, "off")
	conn := dialSatellite(t, suite.server.wsURL, "salon")

	resp := sendCommand(t, conn, suite.fixtures["light_on.wav"], suite.commandTimeout, suite.server.maxBytes)
	if len(resp) == 0 {
		t.Fatal("empty response for light_on.wav")
	}
	waitForState(t, suite.ha, suite.ha.lightID, "on", 10*time.Second)

	resp = sendCommand(t, conn, suite.fixtures["light_off.wav"], suite.commandTimeout, suite.server.maxBytes)
	if len(resp) == 0 {
		t.Fatal("empty response for light_off.wav")
	}
	waitForState(t, suite.ha, suite.ha.lightID, "off", 10*time.Second)
}

func TestNegativeRequest(t *testing.T) {
	resetLight(t, suite.ha, suite.ha.lightID, "off")
	conn := dialSatellite(t, suite.server.wsURL, "salon")

	sendCommand(t, conn, suite.fixtures["nonexistent_device.wav"], suite.commandTimeout, suite.server.maxBytes)
	assertState(t, suite.ha, suite.ha.lightID, "off")
}

func TestNoSpeech(t *testing.T) {
	resetLight(t, suite.ha, suite.ha.lightID, "off")
	conn := dialSatellite(t, suite.server.wsURL, "salon")

	sendCommand(t, conn, suite.fixtures["no_speech.wav"], suite.commandTimeout, suite.server.maxBytes)
	assertState(t, suite.ha, suite.ha.lightID, "off")
}

func dialSatellite(t *testing.T, wsURL, satelliteID string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("connect to satellite gateway: %v", err)
	}
	conn.SetReadLimit(16 << 20)
	t.Cleanup(func() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	return conn
}

func sendCommand(t *testing.T, conn *websocket.Conn, pcm []byte, timeout time.Duration, maxBytes int) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageBinary, pcm); err != nil {
		t.Fatalf("send command audio: %v", err)
	}
	typ, resp, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read command response: %v", err)
	}
	if typ != websocket.MessageBinary {
		t.Fatalf("response message type = %v, want binary", typ)
	}
	if err := validateResponsePCM(resp, maxBytes); err != nil {
		t.Fatalf("invalid response audio: %v", err)
	}
	return resp
}

func resetLight(t *testing.T, ha *homeAssistant, entityID, want string) {
	t.Helper()
	service := "turn_on"
	if want == "off" {
		service = "turn_off"
	}
	if err := ha.callService("light", service, entityID); err != nil {
		t.Fatalf("reset %s to %s: %v", entityID, want, err)
	}
	waitForState(t, ha, entityID, want, 10*time.Second)
}

func waitForState(t *testing.T, ha *homeAssistant, entityID, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	var lastErr error
	for {
		got, err := ha.fetchState(entityID)
		if err == nil {
			last = got
			if got == want {
				return
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			t.Fatalf("state of %s = %q (%v), want %q", entityID, last, lastErr, want)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func assertState(t *testing.T, ha *homeAssistant, entityID, want string) {
	t.Helper()
	got, err := ha.fetchState(entityID)
	if err != nil {
		t.Fatalf("read state of %s: %v", entityID, err)
	}
	if got != want {
		t.Fatalf("state of %s = %q, want %q", entityID, got, want)
	}
}
