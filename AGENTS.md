# AGENTS.md

Read `guidelines/workflow.md` before making any change.

## Purpose
This repository contains the server application of a local voice assistant for Home Assistant, in Spanish. It interprets natural-language smart-home commands with a fine-tuned Small Language Model (LFM2.5-350M) and executes them on Home Assistant without sending audio, transcripts, or home context to third-party servers.

## Brief

### Target user
A single administrator of a home server that runs Home Assistant. The administrator controls common home devices by voice from rooms of the home through an ESP32-S3 satellite. The administrator wants privacy: audio and home data stay on the local network.

### Scope
This repository is the Go server application. It covers the full voice command flow:
- Receives 16 kHz, 16-bit mono PCM audio from the satellite over WebSocket.
- Applies voice activity detection and speech-to-text with sherpa-onnx (Silero VAD, Moonshine base Spanish quantized; Parakeet TDT 0.6B v3 int8 as alternative).
- Interprets the text with the fine-tuned LFM2.5-350M model (Q8_0 GGUF via llama.cpp and a cgo wrapper). The prompt has a fixed 25-tool catalog and the home context. Each satellite has a cached prompt state.
- Validates the model output against the tool catalog.
- Executes validated Home Assistant intents through the local REST API.
- Reads exposed entities and areas from Home Assistant at start, periodically, and on manual reload: areas by REST `/api/template`, exposed entities by WebSocket `homeassistant/expose_entity/list` with an administrator token.
- Implements timers in Go by intercepting the timer intents of the model, without retraining.
- Synthesizes the response with a Spanish Piper voice through sherpa-onnx and returns the audio to the satellite.

The first version supports Spanish commands. It covers 25 native Home Assistant intents: lights on/off, brightness, color and color temperature; switches and plugs; covers; fans; climate; state and temperature queries; eight timer operations; shopping and task lists; date, time and weather. It also gives a short spoken answer, with no tool call, for negative requests: nonexistent device or area, out-of-scope request, ambiguous request, or unsupported request.

The first version assumes one administrator, one Home Assistant instance already installed and configured, and one or more satellites. Model files live in `models/` with SHA-256 verification. The satellite firmware and the dataset and fine-tuning repositories are separate projects.

### Non-goals
- No graphical user interface. Interaction is by voice; configuration is by file, and diagnostics use local logs.
- No satellite firmware, wake-word detection, acoustic echo cancellation, or device-side VAD in this repository.
- No voice authentication and no multi-user support; the assistant does not distinguish speakers.
- No control of security and access devices: locks, alarms, cameras, sirens, or gates.
- No own speech-to-text, text-to-speech, or wake-word models; existing solutions are used.
- No training of a language model from scratch, no dataset generation, and no fine-tuning; those live in separate repositories.
- No general-purpose conversational assistant and no general-knowledge answers.
- No replacement of the Home Assistant IoT communication layer; Home Assistant installation and configuration are out of scope.
- No evaluation of voice model performance.
- No Docker in the deployment path.
- No cloud service for interpretation.

### Success criteria
- The server runs as one Go binary on a CPU-only machine with 2 cores. Memory fits in 4 GB RAM (8 GB only if 4 GB is not feasible). It runs without Docker.
- On real hardware, a command completes end to end: wake word, audio upload, transcription, tool call, Home Assistant execution, and spoken response.
- With the quantized GGUF model in llama.cpp, interpretation reaches the 95.3% accuracy of the fine-tuned model on the frozen 1,182-example test set. This check is pending (see `stack.md`).
- Positive commands execute the correct Home Assistant intent with the correct parameters. Negative commands produce a short spoken answer and no Home Assistant call.
- Timers run in Go and need no model change.
- During command processing, no audio, transcript, or home context leaves the local network. The only exception is the weather query.

## Commands
- Build: `go build ./...`
- Test: `go test ./...`
- Lint: `gofmt -l . && go vet ./...`
- Run: `go run ./cmd/server`

## Critical constraints
- Never send audio, transcripts, or home context to third-party servers for interpretation. Only the weather query may reach a third party, and it must carry no other command data.
- Never store audio in logs or on disk. All logs stay on the server.
- Never commit Home Assistant tokens, credentials, or model weights. The Home Assistant token comes from configuration or the environment.
- Target hardware for the server: CPU only, 2 cores, 4 GB RAM. 8 GB needs owner approval. Do not require a GPU.
- Docker is not part of the deployment.
- Model files live in `models/` and are verified with SHA-256. Never embed them with `go:embed`.
- The license is GPL-3.0. Linked components (espeak-ng through Piper) impose GPL conditions on the binary.
- Keep third-party dependencies minimal.
- Do not add control of security and access devices.

## Where to find things

| Need | Location |
|---|---|
| Project brief: problem, user, scope, non-goals, success criteria | This file, above |
| Method: source of truth, workflow, standing rules | `guidelines/workflow.md` |
| System architecture, boundaries, data flow, glossary | `guidelines/architecture.md` |
| Code conventions, language, patterns, error handling | `guidelines/code_style.md` |
| Testing philosophy and tooling | `guidelines/testing.md` |
| Non-functional requirements: privacy, performance, reliability | `guidelines/non_functional.md` |
| How documentation is organized and maintained | `guidelines/documentation.md` |
| How the code currently works (user-facing) | `docs/user/` |
| How the code currently works (developer-facing) | `docs/dev/` |
| Active implementation plans (completed plans live only in git history) | `plans/<slug>/plan.md` |
