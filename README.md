# Voice Assistant Server

This project's brief — what it is and who it's for, its scope, non-goals and success criteria — lives in [`AGENTS.md`](AGENTS.md). It is kept in one place only; this file does not mirror it.

The repository contains the Go server application of a local voice assistant for Home Assistant in Spanish. The technical stack is described in [`stack.md`](stack.md).

## Getting started

The repository contains the Go module with the fixed tool catalog, the configuration loader, the Home Assistant adapter, and the home service (entity and area snapshot with periodic refresh, `SIGHUP` reload, and validated tool call execution). The command orchestrator, voice pipeline, and satellite gateway arrive in later plans.

These are the commands from the Commands section of `AGENTS.md`:

- Build: `go build ./...`
- Test: `go test ./...`
- Lint: `gofmt -l . && go vet ./...`
- Run: `go run ./cmd/server`

Developer reference for the tool catalog and configuration keys lives under `docs/dev/reference/`.

## Agents and contributors

- Start with [`AGENTS.md`](AGENTS.md); it points to the workflow and everything else.
- Documentation lives under `docs/`, organized as described in `guidelines/documentation.md`.
