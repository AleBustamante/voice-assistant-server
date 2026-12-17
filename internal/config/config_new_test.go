package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadExtendedSettings(t *testing.T) {
	clearConfigEnv(t)
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{
  "home_assistant": {"url": "http://127.0.0.1:8123", "token": "token"},
  "models": {"slm": "models/slm.gguf", "vad": "models/vad.onnx", "stt": "models/stt", "tts": "models/tts"},
  "checksums": {
    "slm": "aa",
    "vad": "bb",
    "stt": {"encoder.onnx": "cc"},
    "tts": {"voice.onnx": "dd"}
  },
  "gateway": {"listen": "127.0.0.1:9090", "max_audio_seconds": 12},
  "satellites": [{"id": "salon", "area": "Sala"}],
  "inference": {"threads": 4, "context_size": 4096, "max_new_tokens": 64}
}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Gateway.Listen != "127.0.0.1:9090" || cfg.Gateway.MaxAudioSeconds != 12 || cfg.Gateway.MaxAudioBytes() != 12*16000*2 {
		t.Errorf("Gateway = %+v", cfg.Gateway)
	}
	if len(cfg.Satellites) != 1 || cfg.Satellites[0].ID != "salon" || cfg.Satellites[0].Area != "Sala" {
		t.Errorf("Satellites = %+v", cfg.Satellites)
	}
	if cfg.Inference != (Inference{Threads: 4, ContextSize: 4096, MaxNewTokens: 64}) {
		t.Errorf("Inference = %+v", cfg.Inference)
	}
	if cfg.Checksums.SLM != "aa" || cfg.Checksums.VAD != "bb" || cfg.Checksums.STT["encoder.onnx"] != "cc" || cfg.Checksums.TTS["voice.onnx"] != "dd" {
		t.Errorf("Checksums = %+v", cfg.Checksums)
	}
}

func TestExtendedEnvOverrides(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HA_URL", "http://127.0.0.1:8123")
	t.Setenv("HA_TOKEN", "token")
	t.Setenv("GATEWAY_LISTEN", "127.0.0.1:7000")
	t.Setenv("GATEWAY_MAX_AUDIO_SECONDS", "5")
	t.Setenv("SLM_THREADS", "3")
	t.Setenv("SLM_CONTEXT_SIZE", "2048")
	t.Setenv("SLM_MAX_NEW_TOKENS", "32")
	t.Setenv("MODEL_SLM_SHA256", "abc")
	t.Setenv("MODEL_STT_SHA256", `{"encoder.onnx":"def"}`)
	t.Setenv("SATELLITES", `[{"id":"cocina","area":"Cocina"}]`)

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Gateway.Listen != "127.0.0.1:7000" || cfg.Gateway.MaxAudioSeconds != 5 {
		t.Errorf("Gateway = %+v", cfg.Gateway)
	}
	if cfg.Inference.Threads != 3 || cfg.Inference.ContextSize != 2048 || cfg.Inference.MaxNewTokens != 32 {
		t.Errorf("Inference = %+v", cfg.Inference)
	}
	if cfg.Checksums.SLM != "abc" || cfg.Checksums.STT["encoder.onnx"] != "def" {
		t.Errorf("Checksums = %+v", cfg.Checksums)
	}
	if len(cfg.Satellites) != 1 || cfg.Satellites[0].ID != "cocina" {
		t.Errorf("Satellites = %+v", cfg.Satellites)
	}
}

func TestExtendedValidation(t *testing.T) {
	base := map[string]string{"HA_URL": "http://127.0.0.1:8123", "HA_TOKEN": "token"}
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"duplicate satellite", map[string]string{"SATELLITES": `[{"id":"a","area":"Sala"},{"id":"a","area":"Cocina"}]`}},
		{"empty satellite id", map[string]string{"SATELLITES": `[{"id":"","area":"Sala"}]`}},
		{"empty satellite area", map[string]string{"SATELLITES": `[{"id":"a","area":""}]`}},
		{"bad satellites json", map[string]string{"SATELLITES": `{`}},
		{"zero max audio", map[string]string{"GATEWAY_MAX_AUDIO_SECONDS": "0"}},
		{"zero threads", map[string]string{"SLM_THREADS": "0"}},
		{"zero context", map[string]string{"SLM_CONTEXT_SIZE": "0"}},
		{"zero max new tokens", map[string]string{"SLM_MAX_NEW_TOKENS": "0"}},
		{"bad stt checksums json", map[string]string{"MODEL_STT_SHA256": `[`}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearConfigEnv(t)
			for k, v := range base {
				t.Setenv(k, v)
			}
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if _, err := Load(""); err == nil {
				t.Fatal("Load succeeded, want error")
			}
		})
	}
}
