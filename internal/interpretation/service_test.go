package interpretation

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
)

type fakeRuntime struct {
	out string
	err error
}

func (f *fakeRuntime) Generate(ctx context.Context, prompt string) (string, error) {
	return f.out, f.err
}

func newTestService(t *testing.T, rt Runtime) *Service {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	return New(cat, rt, log.New(io.Discard, "", 0))
}

func TestInterpretNegativeText(t *testing.T) {
	svc := newTestService(t, &fakeRuntime{out: "No encuentro ese dispositivo.<|im_end|>"})
	res, err := svc.Interpret(context.Background(), Request{Transcript: "enciende el horno", Area: "Sala"})
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if res.Text != "No encuentro ese dispositivo." || len(res.Calls) != 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestInterpretValidToolCall(t *testing.T) {
	svc := newTestService(t, &fakeRuntime{out: `<|tool_call_start|>[HassTurnOn(area="Sala", domain=["light"])]<|tool_call_end|><|im_end|>`})
	res, err := svc.Interpret(context.Background(), Request{Transcript: "enciende las luces", Area: "Sala"})
	if err != nil {
		t.Fatalf("Interpret: %v", err)
	}
	if len(res.Calls) != 1 || res.Calls[0].Name != "HassTurnOn" || res.Text != "" {
		t.Errorf("result = %+v", res)
	}
}

func TestInterpretInvalidOutputAndValidation(t *testing.T) {
	tests := []struct {
		name string
		out  string
		text string
	}{
		{"malformed", `<|tool_call_start|>[HassTurnOn(area=)]<|tool_call_end|>`, ResponseInvalidOutput},
		{"unknown tool", `<|tool_call_start|>[HassFly()]<|tool_call_end|>`, ResponseInvalidOutput},
		{"invalid slot", `<|tool_call_start|>[HassTurnOn(room="Sala")]<|tool_call_end|>`, ResponseInvalidOutput},
		{"timer tool", `<|tool_call_start|>[HassStartTimer(minutes=5)]<|tool_call_end|>`, ResponseTimerUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t, &fakeRuntime{out: tc.out})
			res, err := svc.Interpret(context.Background(), Request{Transcript: "test", Area: "Sala"})
			if err == nil {
				t.Fatal("Interpret succeeded, want error")
			}
			if res.Text != tc.text || len(res.Calls) != 0 {
				t.Errorf("result = %+v, want text %q", res, tc.text)
			}
			if strings.Contains(err.Error(), tc.out) {
				t.Errorf("error contains raw model output: %v", err)
			}
		})
	}
}

func TestInterpretRuntimeError(t *testing.T) {
	svc := newTestService(t, &fakeRuntime{err: errors.New("boom")})
	res, err := svc.Interpret(context.Background(), Request{Transcript: "test", Area: "Sala"})
	if err == nil {
		t.Fatal("Interpret succeeded, want error")
	}
	if res.Text != ResponseGenericError {
		t.Errorf("text = %q", res.Text)
	}
}
