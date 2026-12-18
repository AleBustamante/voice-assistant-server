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

static void slm_log_silent(enum ggml_log_level level, const char * text, void * user_data) {
	(void)level;
	(void)text;
	(void)user_data;
}

static void slm_log_set_silent(void) {
	llama_log_set(slm_log_silent, NULL);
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

static size_t slm_state_seq_size(struct llama_context * ctx, int32_t seq_id) {
	return llama_state_seq_get_size(ctx, (llama_seq_id)seq_id);
}

static size_t slm_state_seq_get(struct llama_context * ctx, uint8_t * dst, size_t size, int32_t seq_id) {
	return llama_state_seq_get_data(ctx, dst, size, (llama_seq_id)seq_id);
}

static size_t slm_state_seq_set(struct llama_context * ctx, const uint8_t * src, size_t size, int32_t seq_id) {
	return llama_state_seq_set_data(ctx, src, size, (llama_seq_id)seq_id);
}
*/
import "C"

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/AleBustamante/voice-assistant-server/internal/modelfile"
)

var backendOnce sync.Once

type opKind int

const (
	opGenerate opKind = iota
	opPrepare
	opGenerateCached
)

type request struct {
	ctx   context.Context
	kind  opKind
	key   string
	text  string
	reply chan response
}

type response struct {
	text string
	err  error
}

type cacheEntry struct {
	digest       [32]byte
	state        []byte
	prefixTokens int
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
	cache        map[string]cacheEntry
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
	if opts.Quiet {
		C.slm_log_set_silent()
	}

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
		cache:        make(map[string]cacheEntry),
	}
	go w.run()
	return w, nil
}

func (w *worker) run() {
	defer close(w.done)
	for req := range w.requests {
		var text string
		var err error
		switch req.kind {
		case opPrepare:
			err = w.prepare(req.key, req.text)
		case opGenerateCached:
			text, err = w.generateCached(req.ctx, req.key, req.text)
		default:
			text, err = w.generate(req.ctx, req.text)
		}
		req.reply <- response{text: text, err: err}
	}
}

func (w *worker) tokenize(text string) ([]C.llama_token, error) {
	if text == "" {
		return nil, fmt.Errorf("slm: empty tokenized prompt")
	}
	ctext := C.CString(text)
	defer C.free(unsafe.Pointer(ctext))
	n := int(C.slm_tokenize(w.vocab, ctext, C.int32_t(len(text)), nil, 0))
	if n < 0 {
		n = -n
	}
	if n == 0 {
		return nil, fmt.Errorf("slm: empty tokenized prompt")
	}
	tokens := make([]C.llama_token, n)
	got := int(C.slm_tokenize(w.vocab, ctext, C.int32_t(len(text)), &tokens[0], C.int32_t(n)))
	if got != n {
		return nil, fmt.Errorf("slm: tokenize prompt failed")
	}
	return tokens, nil
}

func (w *worker) decode(tokens []C.llama_token) error {
	if len(tokens) == 0 {
		return fmt.Errorf("slm: empty token list")
	}
	if rc := C.slm_decode(w.ctx, &tokens[0], C.int32_t(len(tokens))); rc != 0 {
		return fmt.Errorf("slm: decode prompt failed (%d)", int(rc))
	}
	return nil
}

func (w *worker) sample(ctx context.Context) (string, error) {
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

func (w *worker) generate(ctx context.Context, prompt string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	C.slm_memory_clear(w.ctx)

	tokens, err := w.tokenize(prompt)
	if err != nil {
		return "", err
	}
	if len(tokens)+w.maxNewTokens > w.contextSize {
		return "", fmt.Errorf("slm: prompt of %d tokens plus %d new tokens exceeds context size %d", len(tokens), w.maxNewTokens, w.contextSize)
	}
	if err := w.decode(tokens); err != nil {
		return "", err
	}
	return w.sample(ctx)
}

func (w *worker) prepare(key, prefix string) error {
	digest := sha256.Sum256([]byte(prefix))
	if entry, ok := w.cache[key]; ok && entry.digest == digest {
		return nil
	}
	tokens, err := w.tokenize(prefix)
	if err != nil {
		return err
	}
	if len(tokens)+w.maxNewTokens > w.contextSize {
		return fmt.Errorf("slm: prompt prefix of %d tokens plus %d new tokens exceeds context size %d", len(tokens), w.maxNewTokens, w.contextSize)
	}
	C.slm_memory_clear(w.ctx)
	if err := w.decode(tokens); err != nil {
		return err
	}
	size := int(C.slm_state_seq_size(w.ctx, 0))
	if size <= 0 {
		return fmt.Errorf("slm: sequence state save is not supported for key %q", key)
	}
	buf := C.malloc(C.size_t(size))
	if buf == nil {
		return fmt.Errorf("slm: allocate sequence state failed")
	}
	defer C.free(buf)
	got := int(C.slm_state_seq_get(w.ctx, (*C.uint8_t)(buf), C.size_t(size), 0))
	if got <= 0 {
		return fmt.Errorf("slm: save sequence state failed for key %q", key)
	}
	state := C.GoBytes(buf, C.int(got))
	w.cache[key] = cacheEntry{
		digest:       digest,
		state:        state,
		prefixTokens: len(tokens),
	}
	return nil
}

func (w *worker) generateCached(ctx context.Context, key, suffix string) (string, error) {
	entry, ok := w.cache[key]
	if !ok {
		return "", fmt.Errorf("slm: prompt cache key %q is not prepared", key)
	}
	tokens, err := w.tokenize(suffix)
	if err != nil {
		return "", err
	}
	if entry.prefixTokens+len(tokens)+w.maxNewTokens > w.contextSize {
		return "", fmt.Errorf("slm: prompt of %d tokens plus %d new tokens exceeds context size %d", entry.prefixTokens+len(tokens), w.maxNewTokens, w.contextSize)
	}
	C.slm_memory_clear(w.ctx)
	src := C.CBytes(entry.state)
	if src == nil {
		return "", fmt.Errorf("slm: allocate sequence state failed")
	}
	defer C.free(src)
	if n := int(C.slm_state_seq_set(w.ctx, (*C.uint8_t)(src), C.size_t(len(entry.state)), 0)); n == 0 {
		return "", fmt.Errorf("slm: restore sequence state failed for key %q", key)
	}
	if err := w.decode(tokens); err != nil {
		return "", err
	}
	return w.sample(ctx)
}

func (w *worker) enqueue(ctx context.Context, req request) (response, error) {
	req.ctx = ctx
	req.reply = make(chan response, 1)
	select {
	case <-ctx.Done():
		return response{}, ctx.Err()
	case <-w.done:
		return response{}, fmt.Errorf("slm: runtime is closed")
	case w.requests <- req:
	}
	select {
	case <-ctx.Done():
		return response{}, ctx.Err()
	case resp := <-req.reply:
		return resp, nil
	}
}

func (w *worker) Generate(ctx context.Context, prompt string) (string, error) {
	resp, err := w.enqueue(ctx, request{kind: opGenerate, text: prompt})
	if err != nil {
		return "", err
	}
	return resp.text, resp.err
}

func (w *worker) PreparePrompt(ctx context.Context, key, prefix string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := w.enqueue(ctx, request{kind: opPrepare, key: key, text: prefix})
	return err
}

func (w *worker) GenerateCached(ctx context.Context, key, suffix string) (string, error) {
	resp, err := w.enqueue(ctx, request{kind: opGenerateCached, key: key, text: suffix})
	if err != nil {
		return "", err
	}
	return resp.text, resp.err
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
