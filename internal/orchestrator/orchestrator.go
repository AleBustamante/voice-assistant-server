// Package orchestrator runs the stages of one voice command in order: voice
// transcription, interpretation, Home Assistant execution, and response
// synthesis. It is the only module that knows the stage order.
package orchestrator

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/demolog"
	"github.com/AleBustamante/voice-assistant-server/internal/homeservice"
	"github.com/AleBustamante/voice-assistant-server/internal/interpretation"
	"github.com/AleBustamante/voice-assistant-server/internal/voice"
)

// Short Spanish spoken responses for stage outcomes.
const (
	ResponseNoSpeech     = "No escuché ningún comando."
	ResponseActionDone   = "Hecho."
	ResponseActionError  = "No pude completar la acción."
	ResponseGenericError = "No pude procesar el comando."
)

// Voice is the voice stage consumed by the orchestrator.
type Voice interface {
	Transcribe(ctx context.Context, pcm []byte) (voice.Transcript, error)
	Synthesize(ctx context.Context, text string) ([]byte, error)
}

// Interpreter is the interpretation stage consumed by the orchestrator.
type Interpreter interface {
	Interpret(ctx context.Context, req interpretation.Request) (interpretation.Result, error)
}

// Home is the home stage consumed by the orchestrator.
type Home interface {
	Snapshot() homeservice.Snapshot
	Execute(ctx context.Context, calls []catalog.ToolCall) ([]homeservice.Result, error)
}

// Orchestrator runs the command stages in order.
type Orchestrator struct {
	voice       Voice
	interpreter Interpreter
	home        Home
	logger      *log.Logger
	observer    demolog.Observer
}

// New creates an orchestrator.
func New(v Voice, i Interpreter, h Home, logger *log.Logger) *Orchestrator {
	if logger == nil {
		logger = log.Default()
	}
	return &Orchestrator{voice: v, interpreter: i, home: h, logger: logger}
}

// SetObserver installs an optional local event observer for demo mode.
func (o *Orchestrator) SetObserver(obs demolog.Observer) {
	o.observer = obs
}

func (o *Orchestrator) observe(ev demolog.Event) {
	if o.observer != nil {
		o.observer.Observe(ev)
	}
}

// Handle runs one command from PCM audio to response audio. Stage failures
// become a short Spanish spoken response and a local log entry without audio,
// transcript, or model output.
func (o *Orchestrator) Handle(ctx context.Context, satelliteID, area string, pcm []byte) (audio []byte, err error) {
	start := time.Now()
	outcome := "ok"
	defer func() {
		o.observe(demolog.Event{
			Kind:      demolog.KindTotal,
			Satellite: satelliteID,
			Duration:  time.Since(start),
			Outcome:   outcome,
		})
	}()
	o.observe(demolog.Event{Kind: demolog.KindCommand, Satellite: satelliteID})

	voiceStart := time.Now()
	tr, err := o.voice.Transcribe(ctx, pcm)
	if err != nil {
		o.observe(demolog.Event{Kind: demolog.KindVoice, Satellite: satelliteID, Duration: time.Since(voiceStart), Outcome: "error"})
		o.logger.Printf("orchestrator: satellite %s: voice transcription: %v", satelliteID, err)
		outcome = "error"
		return o.respond(ctx, satelliteID, ResponseGenericError)
	}
	o.observe(demolog.Event{Kind: demolog.KindVoice, Satellite: satelliteID, Duration: time.Since(voiceStart), HasSpeech: tr.HasSpeech, Outcome: "ok"})
	if !tr.HasSpeech {
		outcome = "no_speech"
		return o.respond(ctx, satelliteID, ResponseNoSpeech)
	}

	snap := o.home.Snapshot()
	res, err := o.interpreter.Interpret(ctx, interpretation.Request{
		SatelliteID: satelliteID,
		Transcript:  tr.Text,
		Area:        area,
		Entities:    snap.Entities,
	})
	if err != nil {
		o.logger.Printf("orchestrator: satellite %s: interpretation: %v", satelliteID, err)
		text := res.Text
		if strings.TrimSpace(text) == "" {
			text = ResponseGenericError
		}
		outcome = "error"
		return o.respond(ctx, satelliteID, text)
	}
	if strings.TrimSpace(res.Text) != "" {
		outcome = "negative"
		return o.respond(ctx, satelliteID, res.Text)
	}
	if len(res.Calls) == 0 {
		o.logger.Printf("orchestrator: satellite %s: interpretation returned no text and no calls", satelliteID)
		outcome = "error"
		return o.respond(ctx, satelliteID, ResponseGenericError)
	}

	actionStart := time.Now()
	results, err := o.home.Execute(ctx, res.Calls)
	if err != nil {
		o.observe(demolog.Event{
			Kind:         demolog.KindAction,
			Satellite:    satelliteID,
			Duration:     time.Since(actionStart),
			Calls:        res.Calls,
			EntitiesList: snap.Entities,
			Outcome:      "error",
		})
		o.logger.Printf("orchestrator: satellite %s: home execution: %v", satelliteID, err)
		outcome = "error"
		return o.respond(ctx, satelliteID, ResponseActionError)
	}
	demoResults := make([]demolog.ActionResult, 0, len(results))
	var speeches []string
	for _, r := range results {
		demoResults = append(demoResults, demolog.ActionResult{Call: r.Call, Err: r.Err != nil})
		if r.Err != nil {
			o.logger.Printf("orchestrator: satellite %s: home execute %s: %v", satelliteID, r.Call.Name, r.Err)
			continue
		}
		if s := strings.TrimSpace(r.Result.Speech); s != "" {
			speeches = append(speeches, s)
		}
	}
	o.observe(demolog.Event{
		Kind:         demolog.KindAction,
		Satellite:    satelliteID,
		Duration:     time.Since(actionStart),
		Calls:        res.Calls,
		Results:      demoResults,
		EntitiesList: snap.Entities,
		Outcome:      "ok",
	})
	text := strings.Join(speeches, " ")
	if text == "" {
		text = ResponseActionDone
	}
	outcome = "action"
	return o.respond(ctx, satelliteID, text)
}

func (o *Orchestrator) respond(ctx context.Context, satelliteID, text string) ([]byte, error) {
	start := time.Now()
	audio, err := o.voice.Synthesize(ctx, text)
	if err != nil {
		o.observe(demolog.Event{Kind: demolog.KindResponse, Satellite: satelliteID, Duration: time.Since(start), Outcome: "error"})
		o.logger.Printf("orchestrator: satellite %s: voice synthesis: %v", satelliteID, err)
		return nil, fmt.Errorf("synthesize response: %w", err)
	}
	o.observe(demolog.Event{Kind: demolog.KindResponse, Satellite: satelliteID, Duration: time.Since(start), Outcome: "ok"})
	return audio, nil
}
