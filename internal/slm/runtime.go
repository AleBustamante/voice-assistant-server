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
	Quiet        bool
}

// Runtime generates completions for a rendered prompt.
type Runtime interface {
	Generate(ctx context.Context, prompt string) (string, error)
	Close() error
}

// PromptCache is the optional interface a runtime implements to reuse the
// processed system prompt across commands. PreparePrompt processes prefix once
// per key and stores the sequence state; GenerateCached restores that state and
// continues with suffix.
type PromptCache interface {
	PreparePrompt(ctx context.Context, key, prefix string) error
	GenerateCached(ctx context.Context, key, suffix string) (string, error)
}
