// Package sherpa adapts sherpa-onnx (Silero VAD, Parakeet STT, Piper TTS) to
// the voice service interfaces. The native adapter is built with -tags sherpa.
package sherpa

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Options configures the sherpa-onnx adapters and their model checks.
type Options struct {
	VADPath     string
	VADSHA256   string
	STTDir      string
	STTFiles    map[string]string
	TTSDir      string
	TTSFiles    map[string]string
	Threads     int
	StreamChunk int
}

func findPrefixedFile(dir, prefix, suffix string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read model directory %s: %w", dir, err)
	}
	var matches []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			matches = append(matches, name)
		}
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("model directory %s: no file matches %s*%s", dir, prefix, suffix)
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("model directory %s: multiple files match %s*%s: %s", dir, prefix, suffix, strings.Join(matches, ", "))
	}
	return filepath.Join(dir, matches[0]), nil
}

func findTokensFile(dir string) (string, error) {
	path := filepath.Join(dir, "tokens.txt")
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("model directory %s: missing tokens.txt: %w", dir, err)
	}
	return path, nil
}

func findTTSModel(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read model directory %s: %w", dir, err)
	}
	var matches []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".onnx") {
			matches = append(matches, e.Name())
		}
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("model directory %s: no .onnx model file", dir)
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("model directory %s: multiple .onnx model files", dir)
	}
	return filepath.Join(dir, matches[0]), nil
}
