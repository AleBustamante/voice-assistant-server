//go:build !sherpa

package sherpa

import (
	"context"
	"fmt"

	"github.com/AleBustamante/voice-assistant-server/internal/voice"
)

// Engine is unavailable in builds without the sherpa tag.
type Engine struct{}

// New reports that the binary was built without the sherpa-onnx adapter.
func New(opts Options) (*Engine, error) {
	return nil, fmt.Errorf("sherpa: voice adapter requires a build with -tags sherpa and a local sherpa-onnx build")
}

func (e *Engine) Close() error { return nil }

func (e *Engine) Transcribe(ctx context.Context, pcm []byte) (voice.Transcript, error) {
	return voice.Transcript{}, fmt.Errorf("sherpa: voice adapter requires a build with -tags sherpa")
}

func (e *Engine) Synthesize(ctx context.Context, text string) ([]byte, error) {
	return nil, fmt.Errorf("sherpa: voice adapter requires a build with -tags sherpa")
}
