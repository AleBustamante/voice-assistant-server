// Package config loads server configuration from a JSON file and environment
// variables. Environment variables override values from the file.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

// Config is the full server configuration.
type Config struct {
	HomeAssistant HomeAssistant `json:"home_assistant"`
	Home          Home          `json:"home"`
	Models        Models        `json:"models"`
	Checksums     Checksums     `json:"checksums"`
	Gateway       Gateway       `json:"gateway"`
	Satellites    []Satellite   `json:"satellites"`
	Inference     Inference     `json:"inference"`
}

// Home holds the home service settings.
type Home struct {
	RefreshIntervalSeconds int `json:"refresh_interval_seconds"`
}

// RefreshInterval returns the period between entity and area refreshes.
func (h Home) RefreshInterval() time.Duration {
	return time.Duration(h.RefreshIntervalSeconds) * time.Second
}

// HomeAssistant holds the connection settings for the local Home Assistant API.
type HomeAssistant struct {
	URL                     string `json:"url"`
	Token                   string `json:"token"`
	TimeoutSeconds          int    `json:"timeout_seconds"`
	WebSocketTimeoutSeconds int    `json:"websocket_timeout_seconds"`
}

// Timeout returns the HTTP request time limit.
func (h HomeAssistant) Timeout() time.Duration {
	return time.Duration(h.TimeoutSeconds) * time.Second
}

// WebSocketTimeout returns the WebSocket operation time limit.
func (h HomeAssistant) WebSocketTimeout() time.Duration {
	return time.Duration(h.WebSocketTimeoutSeconds) * time.Second
}

// Models holds model file paths inside models/.
type Models struct {
	SLM string `json:"slm"`
	VAD string `json:"vad"`
	STT string `json:"stt"`
	TTS string `json:"tts"`
}

// Checksums holds the expected SHA-256 values for the configured model files.
// STT and TTS are directories, so their maps hold relative file name to hash.
type Checksums struct {
	SLM string            `json:"slm"`
	VAD string            `json:"vad"`
	STT map[string]string `json:"stt"`
	TTS map[string]string `json:"tts"`
}

// Gateway holds the satellite WebSocket settings.
type Gateway struct {
	Listen          string `json:"listen"`
	MaxAudioSeconds int    `json:"max_audio_seconds"`
}

// MaxAudioBytes returns the maximum accepted PCM payload size (16 kHz, 16-bit
// mono).
func (g Gateway) MaxAudioBytes() int {
	return g.MaxAudioSeconds * 16000 * 2
}

// Satellite associates a satellite identifier with a Home Assistant area name.
type Satellite struct {
	ID   string `json:"id"`
	Area string `json:"area"`
}

// Inference holds the SLM runtime settings.
type Inference struct {
	Threads      int `json:"threads"`
	ContextSize  int `json:"context_size"`
	MaxNewTokens int `json:"max_new_tokens"`
}

// Default returns the built-in defaults for non-required values.
func Default() Config {
	return Config{
		HomeAssistant: HomeAssistant{
			TimeoutSeconds:          10,
			WebSocketTimeoutSeconds: 10,
		},
		Home: Home{
			RefreshIntervalSeconds: 300,
		},
		Gateway: Gateway{
			Listen:          "127.0.0.1:8080",
			MaxAudioSeconds: 30,
		},
		Inference: Inference{
			Threads:      2,
			ContextSize:  8192,
			MaxNewTokens: 96,
		},
	}
}

// Load reads an optional JSON configuration file and then applies environment
// overrides. A path of "" skips the file.
func Load(path string) (Config, error) {
	cfg := Default()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read config %s: %w", path, err)
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return Config{}, fmt.Errorf("parse config %s: %w", path, err)
		}
	}

	if err := applyEnv(&cfg); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks required fields and value limits.
func (c Config) Validate() error {
	u, err := url.Parse(c.HomeAssistant.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("home_assistant.url must be an absolute http or https URL")
	}
	if c.HomeAssistant.Token == "" {
		return fmt.Errorf("home_assistant.token is required")
	}
	if c.HomeAssistant.TimeoutSeconds <= 0 {
		return fmt.Errorf("home_assistant.timeout_seconds must be greater than zero")
	}
	if c.HomeAssistant.WebSocketTimeoutSeconds <= 0 {
		return fmt.Errorf("home_assistant.websocket_timeout_seconds must be greater than zero")
	}
	if c.Home.RefreshIntervalSeconds <= 0 {
		return fmt.Errorf("home.refresh_interval_seconds must be greater than zero")
	}
	if c.Gateway.Listen == "" {
		return fmt.Errorf("gateway.listen is required")
	}
	if c.Gateway.MaxAudioSeconds <= 0 {
		return fmt.Errorf("gateway.max_audio_seconds must be greater than zero")
	}
	if c.Inference.Threads <= 0 {
		return fmt.Errorf("inference.threads must be greater than zero")
	}
	if c.Inference.ContextSize <= 0 {
		return fmt.Errorf("inference.context_size must be greater than zero")
	}
	if c.Inference.MaxNewTokens <= 0 {
		return fmt.Errorf("inference.max_new_tokens must be greater than zero")
	}
	seen := make(map[string]bool, len(c.Satellites))
	for i, s := range c.Satellites {
		if s.ID == "" {
			return fmt.Errorf("satellites[%d].id is required", i)
		}
		if s.Area == "" {
			return fmt.Errorf("satellites[%d].area is required", i)
		}
		if seen[s.ID] {
			return fmt.Errorf("satellites[%d].id %q is duplicated", i, s.ID)
		}
		seen[s.ID] = true
	}
	return nil
}

func applyEnv(cfg *Config) error {
	stringEnv("HA_URL", &cfg.HomeAssistant.URL)
	stringEnv("HA_TOKEN", &cfg.HomeAssistant.Token)
	stringEnv("MODEL_SLM_PATH", &cfg.Models.SLM)
	stringEnv("MODEL_VAD_PATH", &cfg.Models.VAD)
	stringEnv("MODEL_STT_PATH", &cfg.Models.STT)
	stringEnv("MODEL_TTS_PATH", &cfg.Models.TTS)
	stringEnv("MODEL_SLM_SHA256", &cfg.Checksums.SLM)
	stringEnv("MODEL_VAD_SHA256", &cfg.Checksums.VAD)
	stringEnv("GATEWAY_LISTEN", &cfg.Gateway.Listen)

	if err := intEnv("HA_TIMEOUT_SECONDS", &cfg.HomeAssistant.TimeoutSeconds); err != nil {
		return err
	}
	if err := intEnv("HA_WEBSOCKET_TIMEOUT_SECONDS", &cfg.HomeAssistant.WebSocketTimeoutSeconds); err != nil {
		return err
	}
	if err := intEnv("HOME_REFRESH_INTERVAL_SECONDS", &cfg.Home.RefreshIntervalSeconds); err != nil {
		return err
	}
	if err := intEnv("GATEWAY_MAX_AUDIO_SECONDS", &cfg.Gateway.MaxAudioSeconds); err != nil {
		return err
	}
	if err := intEnv("SLM_THREADS", &cfg.Inference.Threads); err != nil {
		return err
	}
	if err := intEnv("SLM_CONTEXT_SIZE", &cfg.Inference.ContextSize); err != nil {
		return err
	}
	if err := intEnv("SLM_MAX_NEW_TOKENS", &cfg.Inference.MaxNewTokens); err != nil {
		return err
	}
	if err := jsonEnv("SATELLITES", &cfg.Satellites); err != nil {
		return err
	}
	if err := jsonEnv("MODEL_STT_SHA256", &cfg.Checksums.STT); err != nil {
		return err
	}
	if err := jsonEnv("MODEL_TTS_SHA256", &cfg.Checksums.TTS); err != nil {
		return err
	}
	return nil
}

func stringEnv(key string, dst *string) {
	if v, ok := os.LookupEnv(key); ok {
		*dst = v
	}
}

func intEnv(key string, dst *int) error {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fmt.Errorf("environment variable %s must be an integer: %w", key, err)
	}
	*dst = n
	return nil
}

func jsonEnv(key string, dst any) error {
	v, ok := os.LookupEnv(key)
	if !ok {
		return nil
	}
	if err := json.Unmarshal([]byte(v), dst); err != nil {
		return fmt.Errorf("environment variable %s must be valid JSON: %w", key, err)
	}
	return nil
}
