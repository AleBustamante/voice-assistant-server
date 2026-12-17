package voice

import (
	"context"
	"errors"
	"math"
	"testing"
)

func TestResampleTo16k(t *testing.T) {
	same := ResampleTo16k([]float32{0.1, 0.2}, 16000)
	if len(same) != 2 || same[0] != 0.1 || same[1] != 0.2 {
		t.Errorf("identity resample = %v", same)
	}
	up := ResampleTo16k([]float32{0, 1}, 8000)
	if len(up) != 4 {
		t.Fatalf("upsample length = %d, want 4", len(up))
	}
	if math.Abs(float64(up[0])) > 1e-6 || math.Abs(float64(up[1])-0.5) > 1e-6 || math.Abs(float64(up[2])-1) > 1e-6 {
		t.Errorf("upsample = %v", up)
	}
	down := ResampleTo16k(make([]float32, 32000), 32000)
	if len(down) != 16000 {
		t.Errorf("downsample length = %d, want 16000", len(down))
	}
}

func TestEncodeDecodePCM16(t *testing.T) {
	in := []float32{-2, -0.5, 0, 0.5, 2}
	pcm := EncodePCM16(in)
	if len(pcm) != len(in)*2 {
		t.Fatalf("pcm length = %d", len(pcm))
	}
	out := DecodePCM16(pcm)
	if out[0] < -1 || out[0] > -0.99 {
		t.Errorf("clamped negative = %v", out[0])
	}
	if out[4] < 0.99 || out[4] > 1 {
		t.Errorf("clamped positive = %v", out[4])
	}
	if math.Abs(float64(out[2])) > 1e-4 || math.Abs(float64(out[3])-0.5) > 1e-3 {
		t.Errorf("roundtrip = %v", out)
	}
}

type fakeSTT struct {
	tr  Transcript
	err error
}

func (f fakeSTT) Transcribe(ctx context.Context, pcm []byte) (Transcript, error) {
	return f.tr, f.err
}

type fakeTTS struct {
	pcm []byte
	err error
}

func (f fakeTTS) Synthesize(ctx context.Context, text string) ([]byte, error) {
	return f.pcm, f.err
}

func TestVoiceServiceBoundaries(t *testing.T) {
	svc := New(fakeSTT{tr: Transcript{Text: "  hola  ", HasSpeech: true}}, fakeTTS{pcm: []byte{0, 1}}, nil)
	tr, err := svc.Transcribe(context.Background(), []byte{0, 1})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if tr.Text != "hola" || !tr.HasSpeech {
		t.Errorf("transcript = %+v", tr)
	}

	noSpeech := New(fakeSTT{tr: Transcript{Text: "   ", HasSpeech: true}}, fakeTTS{}, nil)
	tr, err = noSpeech.Transcribe(context.Background(), []byte{0, 1})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if tr.HasSpeech {
		t.Errorf("empty transcript has HasSpeech=true: %+v", tr)
	}

	if _, err := svc.Transcribe(context.Background(), nil); err == nil {
		t.Error("Transcribe accepted empty audio")
	}
	if _, err := svc.Transcribe(context.Background(), []byte{1}); err == nil {
		t.Error("Transcribe accepted odd audio")
	}
	if _, err := svc.Synthesize(context.Background(), "  "); err == nil {
		t.Error("Synthesize accepted empty text")
	}
	if _, err := svc.Synthesize(context.Background(), "hola"); err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	badTTS := New(fakeSTT{}, fakeTTS{pcm: []byte{1}}, nil)
	if _, err := badTTS.Synthesize(context.Background(), "hola"); err == nil {
		t.Error("Synthesize accepted odd PCM")
	}
	errTTS := New(fakeSTT{}, fakeTTS{err: errors.New("boom")}, nil)
	if _, err := errTTS.Synthesize(context.Background(), "hola"); err == nil {
		t.Error("Synthesize hid TTS error")
	}
}
