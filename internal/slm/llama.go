//go:build llama && cgo

package slm

/*
#cgo pkg-config: llama
#include <stdlib.h>
#include <string.h>
#include <llama.h>

static void slm_backend_init(void) {
	llama_backend_init();
}

static struct llama_model * slm_load_model(const char * path) {
	struct llama_model_params params = llama_model_default_params();
	params.n_gpu_layers = 0;
	return llama_model_load_from_file(path, params);
}

static struct llama_context * slm_new_context(struct llama_model * model, int threads, int ctx_size) {
	struct llama_context_params params = llama_context_default_params();
	params.n_ctx = (uint32_t)ctx_size;
	params.n_batch = (uint32_t)ctx_size;
	params.n_threads = threads;
	params.n_threads_batch = threads;
	return llama_init_from_model(model, params);
}

static int32_t slm_decode(struct llama_context * ctx, const llama_token * tokens, int32_t n) {
	struct llama_batch batch = llama_batch_get_one((llama_token *)tokens, n);
	return llama_decode(ctx, batch);
}

static int32_t slm_tokenize(const struct llama_vocab * vocab, const char * text, int32_t len, llama_token * out, int32_t cap) {
	return llama_tokenize(vocab, text, len, out, cap, false, true);
}

static struct llama_sampler * slm_new_greedy(void) {
	struct llama_sampler_chain_params params = llama_sampler_chain_default_params();
	struct llama_sampler * chain = llama_sampler_chain_init(params);
	llama_sampler_chain_add(chain, llama_sampler_init_greedy());
	return chain;
}

static llama_token slm_sample(struct llama_sampler * smpl, struct llama_context * ctx) {
	return llama_sampler_sample(smpl, ctx, -1);
}

static int32_t slm_token_piece(const struct llama_vocab * vocab, llama_token token, char * buf, int32_t cap) {
	return llama_token_to_piece(vocab, token, buf, cap, 0, true);
}

static void slm_memory_clear(struct llama_context * ctx) {
	llama_memory_clear(llama_get_memory(ctx), true);
}
*/
import "C"

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/AleBustamante/voice-assistant-server/internal/modelfile"
)

var backendOnce sync.Once

type request struct {
	ctx    context.Context
	prompt string
	reply  chan response
}

type response struct {
	text string
	err  error
}

type worker struct {
	model        *C.struct_llama_model
	ctx          *C.struct_llama_context
	vocab        *C.struct_llama_vocab
	contextSize  int
	maxNewTokens int
	requests     chan request
	done         chan struct{}
	closeOnce    sync.Once
}

// New verifies the model file and starts the single owner goroutine.
func New(opts Options) (Runtime, error) {
	if opts.Threads <= 0 || opts.ContextSize <= 0 || opts.MaxNewTokens <= 0 {
		return nil, fmt.Errorf("slm: invalid inference options")
	}
	if err := modelfile.VerifyFile(opts.ModelPath, opts.SHA256); err != nil {
		return nil, fmt.Errorf("slm: %w", err)
	}
	backendOnce.Do(func() { C.slm_backend_init() })

	cpath := C.CString(opts.ModelPath)
	defer C.free(unsafe.Pointer(cpath))
	model := C.slm_load_model(cpath)
	if model == nil {
		return nil, fmt.Errorf("slm: load model %s failed", opts.ModelPath)
	}
	ctx := C.slm_new_context(model, C.int(opts.Threads), C.int(opts.ContextSize))
	if ctx == nil {
		C.llama_model_free(model)
		return nil, fmt.Errorf("slm: create context for %s failed", opts.ModelPath)
	}
	w := &worker{
		model:        model,
		ctx:          ctx,
		vocab:        C.llama_model_get_vocab(model),
		contextSize:  opts.ContextSize,
		maxNewTokens: opts.MaxNewTokens,
		requests:     make(chan request),
		done:         make(chan struct{}),
	}
	go w.run()
	return w, nil
}

func (w *worker) run() {
	defer close(w.done)
	for req := range w.requests {
		text, err := w.generate(req.ctx, req.prompt)
		req.reply <- response{text: text, err: err}
	}
}

func (w *worker) generate(ctx context.Context, prompt string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	C.slm_memory_clear(w.ctx)

	cprompt := C.CString(prompt)
	defer C.free(unsafe.Pointer(cprompt))
	n := int(C.slm_tokenize(w.vocab, cprompt, C.int32_t(len(prompt)), nil, 0))
	if n < 0 {
		n = -n
	}
	if n == 0 {
		return "", fmt.Errorf("slm: empty tokenized prompt")
	}
	if n+w.maxNewTokens > w.contextSize {
		return "", fmt.Errorf("slm: prompt of %d tokens plus %d new tokens exceeds context size %d", n, w.maxNewTokens, w.contextSize)
	}
	tokens := C.malloc(C.size_t(n) * C.size_t(unsafe.Sizeof(C.llama_token(0))))
	if tokens == nil {
		return "", fmt.Errorf("slm: allocate prompt tokens failed")
	}
	defer C.free(tokens)
	got := int(C.slm_tokenize(w.vocab, cprompt, C.int32_t(len(prompt)), (*C.llama_token)(tokens), C.int32_t(n)))
	if got != n {
		return "", fmt.Errorf("slm: tokenize prompt failed")
	}
	if rc := C.slm_decode(w.ctx, (*C.llama_token)(tokens), C.int32_t(n)); rc != 0 {
		return "", fmt.Errorf("slm: decode prompt failed (%d)", int(rc))
	}

	sampler := C.slm_new_greedy()
	if sampler == nil {
		return "", fmt.Errorf("slm: create sampler failed")
	}
	defer C.llama_sampler_free(sampler)

	var out strings.Builder
	var piece [1024]C.char
	for i := 0; i < w.maxNewTokens; i++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		tok := C.slm_sample(sampler, w.ctx)
		plen := int(C.slm_token_piece(w.vocab, tok, &piece[0], C.int32_t(len(piece))))
		if plen > 0 {
			out.WriteString(C.GoStringN(&piece[0], C.int(plen)))
			if strings.Contains(out.String(), "<|im_end|>") {
				break
			}
		}
		if C.llama_vocab_is_eog(w.vocab, tok) {
			break
		}
		if i == w.maxNewTokens-1 {
			break
		}
		next := tok
		if rc := C.slm_decode(w.ctx, &next, 1); rc != 0 {
			return "", fmt.Errorf("slm: decode token failed (%d)", int(rc))
		}
	}
	return out.String(), nil
}

func (w *worker) Generate(ctx context.Context, prompt string) (string, error) {
	reply := make(chan response, 1)
	req := request{ctx: ctx, prompt: prompt, reply: reply}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-w.done:
		return "", fmt.Errorf("slm: runtime is closed")
	case w.requests <- req:
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case resp := <-reply:
		return resp.text, resp.err
	}
}

func (w *worker) Close() error {
	w.closeOnce.Do(func() {
		close(w.requests)
		<-w.done
		C.llama_free(w.ctx)
		C.llama_model_free(w.model)
	})
	return nil
}
