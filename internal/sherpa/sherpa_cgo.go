//go:build sherpa && cgo

package sherpa

/*
#cgo pkg-config: sherpa-onnx
#include <stdlib.h>
#include <string.h>
#include "sherpa-onnx/c-api/c-api.h"

static const SherpaOnnxVoiceActivityDetector * voice_create_vad(const char * model, int threads) {
	SherpaOnnxVadModelConfig config;
	memset(&config, 0, sizeof(config));
	config.silero_vad.model = model;
	config.silero_vad.threshold = 0.5f;
	config.silero_vad.min_silence_duration = 0.25f;
	config.silero_vad.min_speech_duration = 0.25f;
	config.silero_vad.max_speech_duration = 20.0f;
	config.silero_vad.window_size = 512;
	config.sample_rate = 16000;
	config.num_threads = threads;
	config.provider = "cpu";
	return SherpaOnnxCreateVoiceActivityDetector(&config, 30.0f);
}

static const SherpaOnnxOfflineRecognizer * voice_create_stt(const char * encoder, const char * decoder, const char * joiner, const char * tokens, int threads) {
	SherpaOnnxOfflineRecognizerConfig config;
	memset(&config, 0, sizeof(config));
	config.feat_config.sample_rate = 16000;
	config.feat_config.feature_dim = 80;
	config.model_config.transducer.encoder = encoder;
	config.model_config.transducer.decoder = decoder;
	config.model_config.transducer.joiner = joiner;
	config.model_config.tokens = tokens;
	config.model_config.model_type = "nemo_transducer";
	config.model_config.num_threads = threads;
	config.model_config.provider = "cpu";
	config.decoding_method = "greedy_search";
	return SherpaOnnxCreateOfflineRecognizer(&config);
}

static const SherpaOnnxOfflineRecognizer * voice_create_stt_moonshine(const char * encoder, const char * merged_decoder, const char * tokens, int threads) {
	SherpaOnnxOfflineRecognizerConfig config;
	memset(&config, 0, sizeof(config));
	config.feat_config.sample_rate = 16000;
	config.feat_config.feature_dim = 80;
	config.model_config.moonshine.encoder = encoder;
	config.model_config.moonshine.merged_decoder = merged_decoder;
	config.model_config.tokens = tokens;
	config.model_config.model_type = "moonshine";
	config.model_config.num_threads = threads;
	config.model_config.provider = "cpu";
	config.decoding_method = "greedy_search";
	return SherpaOnnxCreateOfflineRecognizer(&config);
}

static const SherpaOnnxOfflineTts * voice_create_tts(const char * model, const char * tokens, const char * data_dir, int threads) {
	SherpaOnnxOfflineTtsConfig config;
	memset(&config, 0, sizeof(config));
	config.model.vits.model = model;
	config.model.vits.tokens = tokens;
	config.model.vits.data_dir = data_dir;
	config.model.num_threads = threads;
	config.model.provider = "cpu";
	config.max_num_sentences = 1;
	return SherpaOnnxCreateOfflineTts(&config);
}

static const SherpaOnnxGeneratedAudio * voice_generate_tts(const SherpaOnnxOfflineTts * tts, const char * text, int32_t sid, float speed) {
	return SherpaOnnxOfflineTtsGenerate(tts, text, sid, speed);
}

static const float * audio_samples(const SherpaOnnxGeneratedAudio * audio) { return audio->samples; }
static int32_t audio_n(const SherpaOnnxGeneratedAudio * audio) { return audio->n; }
static int32_t audio_rate(const SherpaOnnxGeneratedAudio * audio) { return audio->sample_rate; }

static const float * segment_samples(const SherpaOnnxSpeechSegment * segment) { return segment->samples; }
static int32_t segment_n(const SherpaOnnxSpeechSegment * segment) { return segment->n; }
*/
import "C"

import (
	"context"
	"fmt"
	"unsafe"

	"github.com/AleBustamante/voice-assistant-server/internal/modelfile"
	"github.com/AleBustamante/voice-assistant-server/internal/voice"
)

// Engine implements voice.STT and voice.TTS with sherpa-onnx.
type Engine struct {
	vad   *C.SherpaOnnxVoiceActivityDetector
	stt   *C.SherpaOnnxOfflineRecognizer
	tts   *C.SherpaOnnxOfflineTts
	chunk int
}

// New verifies the model hashes and creates the VAD, STT, and TTS engines.
func New(opts Options) (*Engine, error) {
	if opts.Threads <= 0 {
		return nil, fmt.Errorf("sherpa: threads must be greater than zero")
	}
	if err := modelfile.VerifyFile(opts.VADPath, opts.VADSHA256); err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}
	if err := modelfile.VerifyDir(opts.STTDir, opts.STTFiles); err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}
	if err := modelfile.VerifyDir(opts.TTSDir, opts.TTSFiles); err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}

	stt, err := findSTTModel(opts.STTDir)
	if err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}
	sttTokens, err := findTokensFile(opts.STTDir)
	if err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}
	ttsModel, err := findTTSModel(opts.TTSDir)
	if err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}
	ttsTokens, err := findTokensFile(opts.TTSDir)
	if err != nil {
		return nil, fmt.Errorf("sherpa: %w", err)
	}
	dataDir := opts.TTSDir + "/espeak-ng-data"

	e := &Engine{chunk: 512}
	if opts.StreamChunk > 0 {
		e.chunk = opts.StreamChunk
	}

	cvad := C.CString(opts.VADPath)
	e.vad = C.voice_create_vad(cvad, C.int(opts.Threads))
	C.free(unsafe.Pointer(cvad))
	if e.vad == nil {
		return nil, fmt.Errorf("sherpa: create VAD from %s failed", opts.VADPath)
	}

	cenc := C.CString(stt.encoder)
	cdec := C.CString(stt.decoder)
	ctok := C.CString(sttTokens)
	if stt.moonshine {
		e.stt = C.voice_create_stt_moonshine(cenc, cdec, ctok, C.int(opts.Threads))
	} else {
		cjoin := C.CString(stt.joiner)
		e.stt = C.voice_create_stt(cenc, cdec, cjoin, ctok, C.int(opts.Threads))
		C.free(unsafe.Pointer(cjoin))
	}
	C.free(unsafe.Pointer(cenc))
	C.free(unsafe.Pointer(cdec))
	C.free(unsafe.Pointer(ctok))
	if e.stt == nil {
		e.Close()
		return nil, fmt.Errorf("sherpa: create STT from %s failed", opts.STTDir)
	}

	cmodel := C.CString(ttsModel)
	cttsTok := C.CString(ttsTokens)
	cdata := C.CString(dataDir)
	e.tts = C.voice_create_tts(cmodel, cttsTok, cdata, C.int(opts.Threads))
	C.free(unsafe.Pointer(cmodel))
	C.free(unsafe.Pointer(cttsTok))
	C.free(unsafe.Pointer(cdata))
	if e.tts == nil {
		e.Close()
		return nil, fmt.Errorf("sherpa: create TTS from %s failed", opts.TTSDir)
	}
	return e, nil
}

// Close releases the native engines.
func (e *Engine) Close() error {
	if e.vad != nil {
		C.SherpaOnnxDestroyVoiceActivityDetector(e.vad)
		e.vad = nil
	}
	if e.stt != nil {
		C.SherpaOnnxDestroyOfflineRecognizer(e.stt)
		e.stt = nil
	}
	if e.tts != nil {
		C.SherpaOnnxDestroyOfflineTts(e.tts)
		e.tts = nil
	}
	return nil
}

// Transcribe detects speech with Silero VAD and transcribes the speech with
// the configured STT model (Moonshine or Parakeet).
func (e *Engine) Transcribe(ctx context.Context, pcm []byte) (voice.Transcript, error) {
	if err := ctx.Err(); err != nil {
		return voice.Transcript{}, err
	}
	samples := voice.DecodePCM16(pcm)
	C.SherpaOnnxVoiceActivityDetectorClear(e.vad)
	for off := 0; off < len(samples); off += e.chunk {
		if err := ctx.Err(); err != nil {
			return voice.Transcript{}, err
		}
		end := off + e.chunk
		if end > len(samples) {
			end = len(samples)
		}
		chunk := samples[off:end]
		if len(chunk) > 0 {
			C.SherpaOnnxVoiceActivityDetectorAcceptWaveform(e.vad, (*C.float)(unsafe.Pointer(&chunk[0])), C.int32_t(len(chunk)))
		}
	}
	C.SherpaOnnxVoiceActivityDetectorFlush(e.vad)
	var speech []float32
	for C.SherpaOnnxVoiceActivityDetectorEmpty(e.vad) == 0 {
		seg := C.SherpaOnnxVoiceActivityDetectorFront(e.vad)
		if seg == nil {
			break
		}
		n := int(C.segment_n(seg))
		if n > 0 {
			src := unsafe.Slice((*float32)(unsafe.Pointer(C.segment_samples(seg))), n)
			speech = append(speech, src...)
		}
		C.SherpaOnnxVoiceActivityDetectorPop(e.vad)
		C.SherpaOnnxDestroySpeechSegment(seg)
	}
	if len(speech) == 0 {
		return voice.Transcript{HasSpeech: false}, nil
	}
	if err := ctx.Err(); err != nil {
		return voice.Transcript{}, err
	}
	stream := C.SherpaOnnxCreateOfflineStream(e.stt)
	if stream == nil {
		return voice.Transcript{}, fmt.Errorf("sherpa: create STT stream failed")
	}
	defer C.SherpaOnnxDestroyOfflineStream(stream)
	C.SherpaOnnxAcceptWaveformOffline(stream, C.int32_t(voice.SampleRate), (*C.float)(unsafe.Pointer(&speech[0])), C.int32_t(len(speech)))
	C.SherpaOnnxDecodeOfflineStream(e.stt, stream)
	res := C.SherpaOnnxGetOfflineStreamResult(stream)
	if res == nil {
		return voice.Transcript{HasSpeech: false}, nil
	}
	defer C.SherpaOnnxDestroyOfflineRecognizerResult(res)
	text := C.GoString(res.text)
	if text == "" {
		return voice.Transcript{HasSpeech: false}, nil
	}
	return voice.Transcript{Text: text, HasSpeech: true}, nil
}

// Synthesize generates response audio with the Piper voice and converts it to
// 16 kHz 16-bit mono PCM.
func (e *Engine) Synthesize(ctx context.Context, text string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctext := C.CString(text)
	defer C.free(unsafe.Pointer(ctext))
	audio := C.voice_generate_tts(e.tts, ctext, 0, 1.0)
	if audio == nil {
		return nil, fmt.Errorf("sherpa: TTS generated no audio")
	}
	defer C.SherpaOnnxDestroyOfflineTtsGeneratedAudio(audio)
	n := int(C.audio_n(audio))
	rate := int(C.audio_rate(audio))
	if n <= 0 || rate <= 0 {
		return nil, fmt.Errorf("sherpa: TTS returned empty audio")
	}
	src := unsafe.Slice((*float32)(unsafe.Pointer(C.audio_samples(audio))), n)
	samples := voice.ResampleTo16k(src, rate)
	return voice.EncodePCM16(samples), nil
}
