# Voice Assistant Server

This project's brief — what it is and who it's for, its scope, non-goals and success criteria — lives in [`AGENTS.md`](AGENTS.md). It is kept in one place only; this file does not mirror it.

The repository contains the Go server application of a local voice assistant for Home Assistant in Spanish. The technical stack is described in [`stack.md`](stack.md).

## Getting started

The repository contains the Go module with the tool catalog, the configuration loader, the Home Assistant adapter, the home service, the voice service and its sherpa-onnx adapter, the interpretation service, the llama.cpp SLM adapter, the command orchestrator, and the satellite WebSocket gateway. The full server runs the command path from PCM audio over WebSocket through VAD, STT, SLM interpretation, Home Assistant execution, and Piper TTS response audio.

These are the commands from the Commands section of `AGENTS.md`:

- Build: `go build ./...`
- Test: `go test ./...`
- Lint: `gofmt -l . && go vet ./...`
- Run: `go run ./cmd/server`

The llama.cpp and sherpa-onnx adapters are guarded by the `llama` and `sherpa` build tags and need local shared builds of those libraries. See [`docs/dev/how-to/build-full-server.md`](docs/dev/how-to/build-full-server.md) to build the full server, and [`docs/dev/how-to/run-manual-voice-test.md`](docs/dev/how-to/run-manual-voice-test.md) to record a command and test it against Home Assistant. The default build compiles without the native libraries and reports a clear startup error. Model files live in `models/` and are verified with SHA-256 at startup.

End-to-end integration tests run against a Home Assistant demo instance in Docker with recorded Spanish audio. They use the `integration` build tag and are not part of `go test ./...`. See [`docs/dev/how-to/run-integration-test.md`](docs/dev/how-to/run-integration-test.md) for recording the fixtures and running `scripts/run-integration-test.sh`.

A live demo runs the real server with a persistent Home Assistant demo instance, readable Spanish logs, prompt-cache preload, a terminal satellite client, and Piper TTS responses. See [`docs/dev/how-to/run-demo.md`](docs/dev/how-to/run-demo.md) for `scripts/run-demo.sh` and `scripts/stop-demo.sh`.

Developer reference for the tool catalog, configuration keys, and the gateway protocol lives under `docs/dev/reference/`. Explanation of the home service and the command flow lives under `docs/dev/explanation/`.

## Agents and contributors

- Start with [`AGENTS.md`](AGENTS.md); it points to the workflow and everything else.
- Documentation lives under `docs/`, organized as described in `guidelines/documentation.md`.
