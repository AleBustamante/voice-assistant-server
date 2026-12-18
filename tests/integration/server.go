//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/config"
	"github.com/AleBustamante/voice-assistant-server/internal/hafix"
	"github.com/AleBustamante/voice-assistant-server/internal/modelfile"
)

// serverProcess is the full server binary running against the test Home
// Assistant instance.
type serverProcess struct {
	dir        string
	logPath    string
	logFile    *os.File
	cmd        *exec.Cmd
	done       chan struct{}
	waitErr    error
	wsURL      string
	maxBytes   int
	stopOnce   sync.Once
	removeOnce sync.Once
}

// checkServerPrerequisites verifies the server binary and model files exist.
func checkServerPrerequisites(root string) (string, error) {
	bin := strings.TrimSpace(os.Getenv("VA_SERVER_BIN"))
	if bin == "" {
		bin = filepath.Join(root, "bin", "voice-assistant-server")
	} else if !filepath.IsAbs(bin) {
		bin = filepath.Join(root, bin)
	}
	info, err := os.Stat(bin)
	if err != nil {
		return "", fmt.Errorf("server binary %s not found; build it with scripts/build-native.sh or set VA_SERVER_BIN: %w", bin, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("server binary path %s is a directory", bin)
	}
	models := filepath.Join(root, "models")
	for _, name := range []string{"slm.gguf", "vad.onnx"} {
		path := filepath.Join(models, name)
		if st, err := os.Stat(path); err != nil || st.IsDir() {
			return "", fmt.Errorf("model file %s is missing", path)
		}
	}
	for _, name := range []string{"stt", "tts"} {
		path := filepath.Join(models, name)
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			return "", fmt.Errorf("model directory %s is missing", path)
		}
	}
	return bin, nil
}

func startServer(root, bin string, ha *homeAssistant, startupTimeout time.Duration) (*serverProcess, error) {
	dir, err := os.MkdirTemp("", "va-integration-server-")
	if err != nil {
		return nil, fmt.Errorf("create server temp dir: %w", err)
	}
	s := &serverProcess{
		dir:      dir,
		done:     make(chan struct{}),
		maxBytes: 30 * 16000 * 2,
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			s.kill()
			s.remove()
		}
	}()

	modelsDir := filepath.Join(root, "models")
	sttSums, err := dirChecksums(filepath.Join(modelsDir, "stt"))
	if err != nil {
		return nil, err
	}
	ttsSums, err := dirChecksums(filepath.Join(modelsDir, "tts"))
	if err != nil {
		return nil, err
	}
	slmSum, err := modelfile.SHA256File(filepath.Join(modelsDir, "slm.gguf"))
	if err != nil {
		return nil, err
	}
	vadSum, err := modelfile.SHA256File(filepath.Join(modelsDir, "vad.onnx"))
	if err != nil {
		return nil, err
	}

	port, err := hafix.FreePort()
	if err != nil {
		return nil, err
	}
	listen := fmt.Sprintf("127.0.0.1:%d", port)

	cfg := config.Default()
	cfg.HomeAssistant.URL = ha.BaseURL
	cfg.HomeAssistant.Token = ha.Token
	cfg.Models = config.Models{
		SLM: filepath.Join(modelsDir, "slm.gguf"),
		VAD: filepath.Join(modelsDir, "vad.onnx"),
		STT: filepath.Join(modelsDir, "stt"),
		TTS: filepath.Join(modelsDir, "tts"),
	}
	cfg.Checksums = config.Checksums{
		SLM: slmSum,
		VAD: vadSum,
		STT: sttSums,
		TTS: ttsSums,
	}
	cfg.Gateway.Listen = listen
	cfg.Satellites = []config.Satellite{{ID: "salon", Area: "Sala"}}

	configData, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode server config: %w", err)
	}
	configPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(configPath, configData, 0o600); err != nil {
		return nil, fmt.Errorf("write server config: %w", err)
	}

	s.logPath = filepath.Join(dir, "server.log")
	s.logFile, err = os.Create(s.logPath)
	if err != nil {
		return nil, fmt.Errorf("create server log: %w", err)
	}

	nativeLibs := filepath.Join(root, ".native", "install", "llama", "lib") + ":" +
		filepath.Join(root, ".native", "install", "sherpa", "lib")
	if existing := os.Getenv("LD_LIBRARY_PATH"); existing != "" {
		nativeLibs += ":" + existing
	}

	s.cmd = exec.Command(bin, "-config", configPath)
	s.cmd.Dir = root
	s.cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+nativeLibs)
	s.cmd.Stdout = s.logFile
	s.cmd.Stderr = s.logFile
	if err := s.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start server binary: %w", err)
	}
	go func() {
		s.waitErr = s.cmd.Wait()
		close(s.done)
	}()

	if err := s.waitReady(root, startupTimeout, 2, ha.areaCount); err != nil {
		return nil, err
	}
	s.wsURL = fmt.Sprintf("ws://%s/ws?satellite=salon", listen)
	cleanupOnErr = false
	return s, nil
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

var snapshotLine = regexp.MustCompile(`home snapshot refreshed: (\d+) entities, (\d+) areas`)

func (s *serverProcess) waitReady(root string, timeout time.Duration, wantEntities, wantAreas int) error {
	deadline := time.Now().Add(timeout)
	for {
		select {
		case <-s.done:
			return fmt.Errorf("server exited before ready: %v\n%s", s.waitErr, hafix.TailFile(s.logPath, 60))
		default:
		}
		data, err := os.ReadFile(s.logPath)
		if err == nil {
			text := string(data)
			if strings.Contains(text, "startup check ok") && strings.Contains(text, "prompt cache preloaded for satellite salon") {
				if m := snapshotLine.FindStringSubmatch(text); m != nil {
					entities, _ := strconv.Atoi(m[1])
					areas, _ := strconv.Atoi(m[2])
					if entities == wantEntities && areas == wantAreas {
						return nil
					}
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("server not ready within %s (want %d entities, %d areas)\n%s",
				timeout, wantEntities, wantAreas, hafix.TailFile(s.logPath, 60))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (s *serverProcess) stop() {
	s.stopOnce.Do(func() {
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-s.done:
			case <-time.After(10 * time.Second):
				_ = s.cmd.Process.Kill()
				<-s.done
			}
		}
		if s.logFile != nil {
			_ = s.logFile.Close()
			s.logFile = nil
		}
	})
}

func (s *serverProcess) kill() {
	// Best-effort cleanup for early setup failures.
	s.stop()
}

func (s *serverProcess) remove() {
	s.removeOnce.Do(func() {
		_ = os.RemoveAll(s.dir)
	})
}
