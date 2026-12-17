package modelfile

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTemp(t *testing.T, dir, name, content string) (string, string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	sum := sha256.Sum256([]byte(content))
	return path, hex.EncodeToString(sum[:])
}

func TestVerifyFile(t *testing.T) {
	dir := t.TempDir()
	path, sum := writeTemp(t, dir, "model.gguf", "weights")
	if err := VerifyFile(path, sum); err != nil {
		t.Fatalf("VerifyFile: %v", err)
	}
	if err := VerifyFile(path, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Errorf("mismatch error = %v", err)
	}
	if err := VerifyFile(filepath.Join(dir, "missing.gguf"), sum); err == nil || !strings.Contains(err.Error(), "missing.gguf") {
		t.Errorf("missing error = %v", err)
	}
	if err := VerifyFile(path, ""); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Errorf("empty hash error = %v", err)
	}
}

func TestVerifyDir(t *testing.T) {
	dir := t.TempDir()
	_, sumA := writeTemp(t, dir, "a.onnx", "a")
	_, sumB := writeTemp(t, dir, "b.onnx", "b")
	files := map[string]string{"a.onnx": sumA, "b.onnx": sumB}
	if err := VerifyDir(dir, files); err != nil {
		t.Fatalf("VerifyDir: %v", err)
	}
	files["b.onnx"] = strings.Repeat("f", 64)
	if err := VerifyDir(dir, files); err == nil {
		t.Error("VerifyDir succeeded with bad hash")
	}
	if err := VerifyDir(dir, nil); err == nil {
		t.Error("VerifyDir succeeded with empty checksum list")
	}
	if err := VerifyDir(filepath.Join(dir, "missing"), map[string]string{"a": sumA}); err == nil {
		t.Error("VerifyDir succeeded on missing directory")
	}
}
