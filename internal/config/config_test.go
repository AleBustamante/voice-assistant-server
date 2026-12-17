package config

import (
	"os"
	"path/filepath"
	"testing"
)

var configEnvKeys = []string{
	"HA_URL", "HA_TOKEN", "HA_TIMEOUT_SECONDS", "HA_WEBSOCKET_TIMEOUT_SECONDS",
	"HOME_REFRESH_INTERVAL_SECONDS",
	"MODEL_SLM_PATH", "MODEL_VAD_PATH", "MODEL_STT_PATH", "MODEL_TTS_PATH",
	"MODEL_SLM_SHA256", "MODEL_VAD_SHA256", "MODEL_STT_SHA256", "MODEL_TTS_SHA256",
	"GATEWAY_LISTEN", "GATEWAY_MAX_AUDIO_SECONDS", "SATELLITES",
	"SLM_THREADS", "SLM_CONTEXT_SIZE", "SLM_MAX_NEW_TOKENS",
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnvKeys {
		old, ok := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func TestLoadFromFile(t *testing.T) {
	clearConfigEnv(t)
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{
  "home_assistant": {
    "url": "http://127.0.0.1:8123",
    "token": "file-token",
    "timeout_seconds": 7,
    "websocket_timeout_seconds": 4
  },
  "home": {
    "refresh_interval_seconds": 60
  },
  "models": {
    "slm": "models/slm.gguf",
    "vad": "models/vad.onnx",
    "stt": "models/stt",
    "tts": "models/tts"
  }
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HomeAssistant.URL != "http://127.0.0.1:8123" || cfg.HomeAssistant.Token != "file-token" {
		t.Errorf("HomeAssistant = %+v", cfg.HomeAssistant)
	}
	if cfg.HomeAssistant.Timeout() != 7e9 || cfg.HomeAssistant.WebSocketTimeout() != 4e9 {
		t.Errorf("timeouts = %v, %v", cfg.HomeAssistant.Timeout(), cfg.HomeAssistant.WebSocketTimeout())
	}
	if cfg.Home.RefreshInterval() != 60e9 {
		t.Errorf("refresh interval = %v, want 60s", cfg.Home.RefreshInterval())
	}
	if cfg.Models != (Models{SLM: "models/slm.gguf", VAD: "models/vad.onnx", STT: "models/stt", TTS: "models/tts"}) {
		t.Errorf("Models = %+v", cfg.Models)
	}
}

func TestEnvOverridesFileAndDefaults(t *testing.T) {
	clearConfigEnv(t)
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{
  "home_assistant": {"url": "http://file:8123", "token": "file-token"}
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("HA_URL", "http://env:8123")
	t.Setenv("HA_TOKEN", "env-token")
	t.Setenv("HA_TIMEOUT_SECONDS", "15")
	t.Setenv("HOME_REFRESH_INTERVAL_SECONDS", "45")
	t.Setenv("MODEL_SLM_PATH", "models/override.gguf")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HomeAssistant.URL != "http://env:8123" || cfg.HomeAssistant.Token != "env-token" {
		t.Errorf("HomeAssistant = %+v", cfg.HomeAssistant)
	}
	if cfg.HomeAssistant.TimeoutSeconds != 15 {
		t.Errorf("timeout = %d, want 15", cfg.HomeAssistant.TimeoutSeconds)
	}
	if cfg.HomeAssistant.WebSocketTimeoutSeconds != 10 {
		t.Errorf("websocket timeout = %d, want default 10", cfg.HomeAssistant.WebSocketTimeoutSeconds)
	}
	if cfg.Home.RefreshIntervalSeconds != 45 {
		t.Errorf("refresh interval = %d, want 45", cfg.Home.RefreshIntervalSeconds)
	}
	if cfg.Models.SLM != "models/override.gguf" {
		t.Errorf("SLM = %q", cfg.Models.SLM)
	}
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	clearConfigEnv(t)
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"missing URL", map[string]string{"HA_TOKEN": "token"}},
		{"bad URL scheme", map[string]string{"HA_URL": "ftp://host", "HA_TOKEN": "token"}},
		{"missing token", map[string]string{"HA_URL": "http://127.0.0.1:8123"}},
		{"zero timeout", map[string]string{"HA_URL": "http://127.0.0.1:8123", "HA_TOKEN": "token", "HA_TIMEOUT_SECONDS": "0"}},
		{"bad timeout", map[string]string{"HA_URL": "http://127.0.0.1:8123", "HA_TOKEN": "token", "HA_TIMEOUT_SECONDS": "abc"}},
		{"zero refresh interval", map[string]string{"HA_URL": "http://127.0.0.1:8123", "HA_TOKEN": "token", "HOME_REFRESH_INTERVAL_SECONDS": "0"}},
		{"bad refresh interval", map[string]string{"HA_URL": "http://127.0.0.1:8123", "HA_TOKEN": "token", "HOME_REFRESH_INTERVAL_SECONDS": "abc"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := Load(""); err == nil {
				t.Fatal("Load succeeded, want error")
			}
		})
	}
}
