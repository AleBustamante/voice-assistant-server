// Package modelfile verifies model files in models/ with SHA-256.
package modelfile

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// SHA256File returns the lowercase hexadecimal SHA-256 of a file.
func SHA256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open model file %s: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read model file %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyFile checks that path exists and has the expected SHA-256.
func VerifyFile(path, want string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("model path is empty")
	}
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" {
		return fmt.Errorf("model %s: missing expected SHA-256", path)
	}
	got, err := SHA256File(path)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("model %s: SHA-256 mismatch: got %s, want %s", path, got, want)
	}
	return nil
}

// VerifyDir checks the listed files inside dir against their expected SHA-256.
func VerifyDir(dir string, files map[string]string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("model directory path is empty")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("model directory %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("model path %s is not a directory", dir)
	}
	if len(files) == 0 {
		return fmt.Errorf("model directory %s: missing expected SHA-256 list", dir)
	}
	for name, want := range files {
		if err := VerifyFile(filepath.Join(dir, name), want); err != nil {
			return err
		}
	}
	return nil
}
