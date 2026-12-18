// Command demo-setup prepares the persistent Home Assistant demo instance and
// writes the local server configuration under .demo/. It starts or reuses the
// demo container, onboards once, creates or reuses a token, configures four
// Spanish-named entities in area Sala, and resets their initial states.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/config"
	"github.com/AleBustamante/voice-assistant-server/internal/hafix"
	"github.com/AleBustamante/voice-assistant-server/internal/modelfile"
)

const (
	demoDir         = ".demo"
	haConfigDir     = ".demo/homeassistant/config"
	configPath      = ".demo/config.json"
	credentialsPath = ".demo/ha-credentials.json"
	namesPath       = ".demo/ha-names.json"
	demoYAMLPath    = "demo/homeassistant/configuration.yaml"

	haURL         = "http://127.0.0.1:8123"
	containerName = "voice-assistant-demo-ha"
	demoArea      = "Sala"

	demoUsername = "demo"
	demoPassword = "voice-assistant-demo"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type demoEntity struct {
	EntityID string
	Name     string
	Domain   string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "demo setup:", err)
		os.Exit(1)
	}
}

func run() error {
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		return fmt.Errorf("run demo setup from the repository root: %w", err)
	}
	if err := ensureImage(); err != nil {
		return err
	}
	if err := os.MkdirAll(demoDir, 0o700); err != nil {
		return fmt.Errorf("create demo dir: %w", err)
	}

	inst, err := hafix.EnsurePersistent(hafix.PersistentOptions{
		ConfigDir:      haConfigDir,
		ConfigYAMLPath: demoYAMLPath,
		ContainerName:  containerName,
		Port:           8123,
		StartupTimeout: 180 * time.Second,
	})
	if err != nil {
		return err
	}

	creds := credentials{Username: demoUsername, Password: demoPassword}
	if data, err := os.ReadFile(credentialsPath); err == nil {
		var saved credentials
		if json.Unmarshal(data, &saved) == nil && saved.Username != "" && saved.Password != "" {
			creds = saved
		}
	}

	if err := ensureToken(inst, creds); err != nil {
		return err
	}
	if err := writeCredentials(creds); err != nil {
		return err
	}

	entities, err := configure(inst)
	if err != nil {
		return err
	}
	if err := writeServerConfig(inst.Token); err != nil {
		return err
	}

	fmt.Printf("Home Assistant: %s\n", haURL)
	fmt.Printf("usuario: %s\n", creds.Username)
	fmt.Printf("contraseña: %s\n", creds.Password)
	fmt.Printf("entidades expuestas:\n")
	for _, e := range entities {
		fmt.Printf("  - %s (%s)\n", e.Name, e.EntityID)
	}
	fmt.Printf("configuración del servidor: %s\n", configPath)
	return nil
}

func ensureImage() error {
	if err := hafix.CheckDocker(false); err != nil {
		return err
	}
	if err := exec.Command("docker", "image", "inspect", hafix.Image).Run(); err == nil {
		return nil
	}
	fmt.Println("descargando la imagen de Home Assistant...")
	return hafix.PullImage()
}

func ensureToken(inst *hafix.Instance, creds credentials) error {
	// Reuse a previously stored token when it still works.
	if data, err := os.ReadFile(configPath); err == nil {
		var cfg config.Config
		if json.Unmarshal(data, &cfg) == nil && cfg.HomeAssistant.Token != "" {
			inst.Token = cfg.HomeAssistant.Token
			if inst.TokenValid() {
				return nil
			}
			inst.Token = ""
		}
	}

	done, err := inst.OnboardingUserDone()
	if err != nil {
		return err
	}
	if !done {
		if err := inst.Bootstrap("Voice Assistant Demo", creds.Username, creds.Password, 365); err != nil {
			return err
		}
		return nil
	}
	accessToken, err := inst.Login(creds.Username, creds.Password)
	if err != nil {
		return fmt.Errorf("Home Assistant is already onboarded and the saved token is missing or invalid; remove %s to start clean: %w", demoDir, err)
	}
	if err := inst.CompleteOnboarding(accessToken); err != nil {
		return fmt.Errorf("finish Home Assistant onboarding: %w", err)
	}
	token, err := inst.CreateLongLivedToken(accessToken, "voice-assistant-demo", 365)
	if err != nil {
		return err
	}
	inst.Token = token
	return nil
}

func writeCredentials(creds credentials) error {
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}
	if err := os.WriteFile(credentialsPath, data, 0o600); err != nil {
		return fmt.Errorf("write credentials: %w", err)
	}
	return nil
}

func configure(inst *hafix.Instance) ([]demoEntity, error) {
	states, err := waitForStates(inst, 120*time.Second)
	if err != nil {
		return nil, err
	}
	byDomain := make(map[string][]string)
	for id := range states {
		domain := strings.SplitN(id, ".", 2)[0]
		byDomain[domain] = append(byDomain[domain], id)
	}
	for domain := range byDomain {
		sort.Strings(byDomain[domain])
	}
	lightID, err := chooseLight(inst, byDomain["light"])
	if err != nil {
		return nil, err
	}
	switchID := chooseSwitch(states, byDomain["switch"])
	coverID := chooseCover(inst, byDomain["cover"])
	fanID := chooseFan(inst, byDomain["fan"])
	if lightID == "" || switchID == "" || coverID == "" || fanID == "" {
		return nil, fmt.Errorf("demo entities missing: light=%q switch=%q cover=%q fan=%q", lightID, switchID, coverID, fanID)
	}

	entities := []demoEntity{
		{EntityID: lightID, Name: "Luz de la sala", Domain: "light"},
		{EntityID: switchID, Name: "Enchufe de la sala", Domain: "switch"},
		{EntityID: coverID, Name: "Cortina de la sala", Domain: "cover"},
		{EntityID: fanID, Name: "Ventilador de la sala", Domain: "fan"},
	}

	conn, err := hafix.DialWS(inst.BaseURL, inst.Token)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	areaID, _, err := hafix.EnsureArea(conn, demoArea)
	if err != nil {
		return nil, err
	}
	allIDs := make([]string, 0, len(states))
	for id := range states {
		allIDs = append(allIDs, id)
	}
	sort.Strings(allIDs)

	names := loadNames()
	chosen := make(map[string]bool, len(entities))
	for _, e := range entities {
		chosen[e.EntityID] = true
	}
	// Restore the original friendly name of any entity that was selected on
	// an earlier run but is not part of the current four demo entities.
	for id, original := range names {
		if chosen[id] {
			continue
		}
		if err := hafix.RenameEntity(conn, id, original); err != nil {
			return nil, fmt.Errorf("restore name of %s: %w", id, err)
		}
		delete(names, id)
	}

	wantedIDs := make([]string, 0, len(entities))
	for _, e := range entities {
		if err := hafix.AssignArea(conn, e.EntityID, areaID); err != nil {
			return nil, fmt.Errorf("assign area to %s: %w", e.EntityID, err)
		}
		if _, ok := names[e.EntityID]; !ok {
			original, err := inst.FetchFriendlyName(e.EntityID)
			if err != nil {
				return nil, fmt.Errorf("read name of %s: %w", e.EntityID, err)
			}
			names[e.EntityID] = original
		}
		if err := hafix.RenameEntity(conn, e.EntityID, e.Name); err != nil {
			return nil, fmt.Errorf("rename %s: %w", e.EntityID, err)
		}
		if err := inst.WaitFriendlyName(e.EntityID, e.Name, 10*time.Second); err != nil {
			return nil, err
		}
		wantedIDs = append(wantedIDs, e.EntityID)
	}
	if err := saveNames(names); err != nil {
		return nil, err
	}

	if err := hafix.ExposeEntities(conn, allIDs, false); err != nil {
		return nil, fmt.Errorf("hide all entities from conversation: %w", err)
	}
	if err := hafix.ExposeEntities(conn, wantedIDs, true); err != nil {
		return nil, fmt.Errorf("expose demo entities: %w", err)
	}
	got, err := hafix.ExposedConversation(conn)
	if err != nil {
		return nil, err
	}
	want := append([]string(nil), wantedIDs...)
	sort.Strings(want)
	if len(got) != len(want) {
		return nil, fmt.Errorf("conversation exposure is %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			return nil, fmt.Errorf("conversation exposure is %v, want %v", got, want)
		}
	}

	for id := range states {
		if !strings.HasPrefix(id, "climate.") {
			continue
		}
		if _, err := conn.Call("config/entity_registry/update", map[string]any{
			"entity_id":   id,
			"disabled_by": "user",
		}); err != nil {
			return nil, fmt.Errorf("disable %s: %w", id, err)
		}
	}

	if err := resetStates(inst, lightID, switchID, coverID, fanID); err != nil {
		return nil, err
	}
	return entities, nil
}

func loadNames() map[string]string {
	names := make(map[string]string)
	if data, err := os.ReadFile(namesPath); err == nil {
		_ = json.Unmarshal(data, &names)
	}
	return names
}

func saveNames(names map[string]string) error {
	data, err := json.MarshalIndent(names, "", "  ")
	if err != nil {
		return fmt.Errorf("encode entity names: %w", err)
	}
	if err := os.WriteFile(namesPath, data, 0o600); err != nil {
		return fmt.Errorf("write entity names: %w", err)
	}
	return nil
}

func waitForStates(inst *hafix.Instance, timeout time.Duration) (map[string]string, error) {
	deadline := time.Now().Add(timeout)
	for {
		states, err := inst.FetchStates()
		if err == nil {
			has := map[string]bool{}
			for id := range states {
				domain := strings.SplitN(id, ".", 2)[0]
				has[domain] = true
			}
			if has["light"] && has["switch"] && has["cover"] && has["fan"] {
				return states, nil
			}
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for demo light, switch, cover, and fan entities")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func chooseLight(inst *hafix.Instance, ids []string) (string, error) {
	bestID := ""
	bestScore := -1
	for _, id := range ids {
		attrs, err := inst.FetchStateAttributes(id)
		if err != nil {
			continue
		}
		score := 0
		modes, _ := attrs["supported_color_modes"].([]any)
		for _, m := range modes {
			mode, _ := m.(string)
			switch mode {
			case "rgb", "rgbw", "rgbww", "xy", "hs":
				score += 2
			case "color_temp", "color_temp_kelvin":
				score++
			}
		}
		if score > bestScore {
			bestScore = score
			bestID = id
		}
	}
	return bestID, nil
}

func chooseSwitch(states map[string]string, ids []string) string {
	for _, id := range ids {
		if id == "switch.ac" {
			return id
		}
	}
	for _, id := range ids {
		if strings.Contains(strings.ToLower(id), "ac") {
			return id
		}
	}
	return firstOrEmpty(ids)
}

func chooseCover(inst *hafix.Instance, ids []string) string {
	var withPosition []string
	for _, id := range ids {
		attrs, err := inst.FetchStateAttributes(id)
		if err != nil {
			continue
		}
		features, _ := attrs["supported_features"].(float64)
		if int(features)&4 == 0 {
			continue
		}
		withPosition = append(withPosition, id)
		class, _ := attrs["device_class"].(string)
		switch class {
		case "window", "curtain", "blind", "shade", "awning", "damper":
			return id
		}
	}
	if len(withPosition) > 0 {
		return withPosition[0]
	}
	return firstOrEmpty(ids)
}

func chooseFan(inst *hafix.Instance, ids []string) string {
	bestID := ""
	bestScore := -1
	for _, id := range ids {
		attrs, err := inst.FetchStateAttributes(id)
		if err != nil {
			continue
		}
		score := 0
		if _, ok := attrs["percentage"].(float64); ok {
			score++
		}
		if step, ok := attrs["percentage_step"].(float64); ok && step > 0 {
			score++
		}
		if score > bestScore {
			bestScore = score
			bestID = id
		}
	}
	return bestID
}

func firstOrEmpty(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func resetStates(inst *hafix.Instance, lightID, switchID, coverID, fanID string) error {
	if err := inst.CallService("light", "turn_off", lightID, nil); err != nil {
		return fmt.Errorf("reset light: %w", err)
	}
	if err := inst.CallService("switch", "turn_off", switchID, nil); err != nil {
		return fmt.Errorf("reset switch: %w", err)
	}
	if err := inst.CallService("cover", "close_cover", coverID, nil); err != nil {
		return fmt.Errorf("reset cover: %w", err)
	}
	if err := inst.CallService("fan", "turn_off", fanID, nil); err != nil {
		return fmt.Errorf("reset fan: %w", err)
	}
	return nil
}

func writeServerConfig(token string) error {
	cfg := config.Default()
	cfg.HomeAssistant.URL = haURL
	cfg.HomeAssistant.Token = token
	cfg.Home.RefreshIntervalSeconds = 10
	cfg.Models = config.Models{
		SLM: "models/slm.gguf",
		VAD: "models/vad.onnx",
		STT: "models/stt",
		TTS: "models/tts",
	}
	slmSum, err := modelfile.SHA256File(cfg.Models.SLM)
	if err != nil {
		return err
	}
	vadSum, err := modelfile.SHA256File(cfg.Models.VAD)
	if err != nil {
		return err
	}
	sttSums, err := dirChecksums(cfg.Models.STT)
	if err != nil {
		return err
	}
	ttsSums, err := dirChecksums(cfg.Models.TTS)
	if err != nil {
		return err
	}
	cfg.Checksums = config.Checksums{
		SLM: slmSum,
		VAD: vadSum,
		STT: sttSums,
		TTS: ttsSums,
	}
	cfg.Gateway.Listen = "127.0.0.1:8080"
	cfg.Satellites = []config.Satellite{{ID: "salon", Area: "Sala"}}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode server config: %w", err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		return fmt.Errorf("write server config: %w", err)
	}
	return nil
}

func dirChecksums(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read model directory %s: %w", dir, err)
	}
	sums := make(map[string]string)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		sum, err := modelfile.SHA256File(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		sums[e.Name()] = sum
	}
	if len(sums) == 0 {
		return nil, fmt.Errorf("model directory %s has no files", dir)
	}
	return sums, nil
}
