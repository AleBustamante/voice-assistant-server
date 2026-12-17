//go:build !llama

package slm

import "fmt"

// New reports that the binary was built without the llama.cpp adapter.
func New(opts Options) (Runtime, error) {
	return nil, fmt.Errorf("slm: runtime requires a build with -tags llama and a local llama.cpp build")
}
