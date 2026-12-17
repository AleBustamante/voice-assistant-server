// Package slm defines the SLM runtime interface and loads the local llama.cpp
// adapter when the binary is built with -tags llama.
package slm

import "context"

// Options configures the SLM runtime.
type Options struct {
	ModelPath    string
	SHA256       string
	Threads      int
	ContextSize  int
	MaxNewTokens int
}

// Runtime generates completions for a rendered prompt.
type Runtime interface {
	Generate(ctx context.Context, prompt string) (string, error)
	Close() error
}
