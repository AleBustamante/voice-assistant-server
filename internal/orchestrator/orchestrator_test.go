package orchestrator

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"testing"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
	"github.com/AleBustamante/voice-assistant-server/internal/homeservice"
	"github.com/AleBustamante/voice-assistant-server/internal/interpretation"
	"github.com/AleBustamante/voice-assistant-server/internal/voice"
)

type fakeVoice struct {
	tr       voice.Transcript
	trErr    error
	synthErr error
	spoken   []string
}

func (f *fakeVoice) Transcribe(ctx context.Context, pcm []byte) (voice.Transcript, error) {
	return f.tr, f.trErr
}

func (f *fakeVoice) Synthesize(ctx context.Context, text string) ([]byte, error) {
	f.spoken = append(f.spoken, text)
	if f.synthErr != nil {
		return nil, f.synthErr
	}
	return []byte("audio:" + text), nil
}

type fakeInterpreter struct {
	res     interpretation.Result
	err     error
	calls   int
	lastReq interpretation.Request
}

func (f *fakeInterpreter) Interpret(ctx context.Context, req interpretation.Request) (interpretation.Result, error) {
	f.calls++
	f.lastReq = req
	return f.res, f.err
}

type fakeHome struct {
	snapshot homeservice.Snapshot
	results  []homeservice.Result
	err      error
	calls    [][]catalog.ToolCall
}

func (f *fakeHome) Snapshot() homeservice.Snapshot { return f.snapshot }

func (f *fakeHome) Execute(ctx context.Context, calls []catalog.ToolCall) ([]homeservice.Result, error) {
	f.calls = append(f.calls, calls)
	return f.results, f.err
}

var logBuffer bytes.Buffer

func newTestOrchestrator(v Voice, i Interpreter, h Home) *Orchestrator {
	logBuffer.Reset()
	return New(v, i, h, log.New(io.Discard, "", 0))
}

func TestHandlePositive(t *testing.T) {
	v := &fakeVoice{tr: voice.Transcript{Text: "enciende las luces", HasSpeech: true}}
	call := catalog.ToolCall{Name: "HassTurnOn", Arguments: map[string]any{"area": "Sala", "domain": []any{"light"}}}
	i := &fakeInterpreter{res: interpretation.Result{Calls: []catalog.ToolCall{call}}}
	h := &fakeHome{
		snapshot: homeservice.Snapshot{Entities: []home.Entity{{ID: "light.sala", Domain: "light", FriendlyName: "Luz", Area: "Sala"}}},
		results:  []homeservice.Result{{Call: call, Result: home.IntentResult{Speech: "Listo"}}},
	}
	o := newTestOrchestrator(v, i, h)
	audio, err := o.Handle(context.Background(), "salon", "Sala", []byte{0, 1})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if string(audio) != "audio:Listo" {
		t.Errorf("audio = %q", audio)
	}
	if len(h.calls) != 1 || h.calls[0][0].Name != "HassTurnOn" {
		t.Errorf("home calls = %+v", h.calls)
	}
	if i.lastReq.Area != "Sala" || i.lastReq.Transcript != "enciende las luces" || len(i.lastReq.Entities) != 1 {
		t.Errorf("interpret request = %+v", i.lastReq)
	}
}

func TestHandleNegative(t *testing.T) {
	v := &fakeVoice{tr: voice.Transcript{Text: "enciende el horno", HasSpeech: true}}
	i := &fakeInterpreter{res: interpretation.Result{Text: "No encuentro «horno»."}}
	h := &fakeHome{}
	o := newTestOrchestrator(v, i, h)
	audio, err := o.Handle(context.Background(), "salon", "Sala", []byte{0, 1})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if string(audio) != "audio:No encuentro «horno»." {
		t.Errorf("audio = %q", audio)
	}
	if len(h.calls) != 0 {
		t.Error("home Execute called on negative request")
	}
}

func TestHandleNoSpeech(t *testing.T) {
	v := &fakeVoice{tr: voice.Transcript{HasSpeech: false}}
	i := &fakeInterpreter{}
	h := &fakeHome{}
	o := newTestOrchestrator(v, i, h)
	audio, err := o.Handle(context.Background(), "salon", "Sala", []byte{0, 1})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if string(audio) != "audio:"+ResponseNoSpeech {
		t.Errorf("audio = %q", audio)
	}
	if i.calls != 0 {
		t.Error("interpretation called without speech")
	}
}

func TestHandleStageFailures(t *testing.T) {
	tests := []struct {
		name string
		v    *fakeVoice
		i    *fakeInterpreter
		h    *fakeHome
		text string
	}{
		{
			name: "transcription error",
			v:    &fakeVoice{trErr: errors.New("stt down")},
			i:    &fakeInterpreter{},
			h:    &fakeHome{},
			text: ResponseGenericError,
		},
		{
			name: "invalid model output",
			v:    &fakeVoice{tr: voice.Transcript{Text: "test", HasSpeech: true}},
			i:    &fakeInterpreter{res: interpretation.Result{Text: interpretation.ResponseInvalidOutput}, err: errors.New("bad output")},
			h:    &fakeHome{},
			text: interpretation.ResponseInvalidOutput,
		},
		{
			name: "timer tool",
			v:    &fakeVoice{tr: voice.Transcript{Text: "test", HasSpeech: true}},
			i:    &fakeInterpreter{res: interpretation.Result{Text: interpretation.ResponseTimerUnsupported}, err: errors.New("timer")},
			h:    &fakeHome{},
			text: interpretation.ResponseTimerUnsupported,
		},
		{
			name: "home error",
			v:    &fakeVoice{tr: voice.Transcript{Text: "test", HasSpeech: true}},
			i:    &fakeInterpreter{res: interpretation.Result{Calls: []catalog.ToolCall{{Name: "HassTurnOn"}}}},
			h:    &fakeHome{err: errors.New("ha down")},
			text: ResponseActionError,
		},
		{
			name: "call errors",
			v:    &fakeVoice{tr: voice.Transcript{Text: "test", HasSpeech: true}},
			i:    &fakeInterpreter{res: interpretation.Result{Calls: []catalog.ToolCall{{Name: "HassTurnOn"}}}},
			h: &fakeHome{results: []homeservice.Result{
				{Call: catalog.ToolCall{Name: "HassTurnOn"}, Err: errors.New("not found")},
			}},
			text: ResponseActionDone,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o := newTestOrchestrator(tc.v, tc.i, tc.h)
			audio, err := o.Handle(context.Background(), "salon", "Sala", []byte{0, 1})
			if err != nil {
				t.Fatalf("Handle: %v", err)
			}
			if string(audio) != "audio:"+tc.text {
				t.Errorf("audio = %q, want %q", audio, "audio:"+tc.text)
			}
		})
	}
}

func TestHandleSynthesisFailure(t *testing.T) {
	v := &fakeVoice{tr: voice.Transcript{Text: "hola", HasSpeech: true}, synthErr: errors.New("tts down")}
	i := &fakeInterpreter{res: interpretation.Result{Text: "Hola."}}
	o := newTestOrchestrator(v, i, &fakeHome{})
	if _, err := o.Handle(context.Background(), "salon", "Sala", []byte{0, 1}); err == nil {
		t.Fatal("Handle succeeded without synthesis, want error")
	}
}
