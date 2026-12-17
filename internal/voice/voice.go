// Package voice converts command audio into text (VAD + STT) and response text
// into 16 kHz 16-bit mono PCM audio (TTS).
package voice

import (
	"context"
	"fmt"
	"log"
	"strings"
)

// SampleRate is the satellite audio sample rate.
const SampleRate = 16000

// Transcript is the result of voice activity detection and speech-to-text.
type Transcript struct {
	Text      string
	HasSpeech bool
}

// STT transcribes one complete PCM command.
type STT interface {
	Transcribe(ctx context.Context, pcm []byte) (Transcript, error)
}

// TTS synthesizes text into 16 kHz 16-bit little-endian mono PCM.
type TTS interface {
	Synthesize(ctx context.Context, text string) ([]byte, error)
}

// Service is the voice service used by the orchestrator.
type Service struct {
	stt    STT
	tts    TTS
	logger *log.Logger
}

// New creates a voice service.
func New(stt STT, tts TTS, logger *log.Logger) *Service {
	if logger == nil {
		logger = log.Default()
	}
	return &Service{stt: stt, tts: tts, logger: logger}
}

// ValidatePCM checks the 16-bit mono PCM payload shape.
func ValidatePCM(pcm []byte) error {
	if len(pcm) == 0 {
		return fmt.Errorf("empty audio payload")
	}
	if len(pcm)%2 != 0 {
		return fmt.Errorf("audio payload has odd byte length %d", len(pcm))
	}
	return nil
}

// Transcribe validates the audio and returns the transcript. Empty text means
// no speech was detected.
func (s *Service) Transcribe(ctx context.Context, pcm []byte) (Transcript, error) {
	if err := ValidatePCM(pcm); err != nil {
		return Transcript{}, err
	}
	tr, err := s.stt.Transcribe(ctx, pcm)
	if err != nil {
		return Transcript{}, err
	}
	tr.Text = strings.TrimSpace(tr.Text)
	if tr.Text == "" {
		tr.HasSpeech = false
	}
	return tr, nil
}

// Synthesize turns response text into 16 kHz 16-bit mono PCM.
func (s *Service) Synthesize(ctx context.Context, text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("empty response text")
	}
	pcm, err := s.tts.Synthesize(ctx, text)
	if err != nil {
		return nil, err
	}
	if err := ValidatePCM(pcm); err != nil {
		return nil, fmt.Errorf("invalid synthesized audio: %w", err)
	}
	return pcm, nil
}
