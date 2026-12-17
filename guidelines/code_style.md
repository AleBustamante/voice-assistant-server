# Code Style

> Conventions and patterns for writing code in this project: language, formatting, naming, module structure, error handling. It covers *how* code is written — not what the code currently does (`docs/dev/`) and not how the system is structured at a high level (`architecture.md`).

## Language

Everything in the project is in English: docs, plans, code comments, commit messages, and code identifiers. The only exception is the user-facing language: spoken responses and the model prompt stay in Spanish.

## Formatting & tooling

Go code is formatted with `gofmt` and checked with `go vet`; both run as the lint command in `AGENTS.md`. No separate linter configuration exists yet. Use stable releases of tools and dependencies, never pre-releases. For Go, use the latest stable release, or the previous stable release when the package repository of the development machine has not updated yet.

## Naming conventions

Follow standard Go naming: lowercase package names, short camel-case identifiers, and descriptive exported names. Use the domain terms from the Glossary in `guidelines/architecture.md`: `ToolCall`, `Catalog`, `Intent`, `Entity`, `Area`, `Satellite`, `HomeContext`, `PromptCache`. Files use snake_case.

## Module/file structure

The code layout follows the layers of `guidelines/architecture.md`, using `internal/` for non-public packages:

- `cmd/server/`: binary entry point.
- `internal/catalog/`: fixed tool catalog and tool call validation.
- `internal/config/`: configuration loader.
- `internal/home/`: home service interface and shared types.
- `internal/homeassistant/`: Home Assistant API adapter.
- `internal/homeservice/`: home service (entity and area snapshot and tool call execution).

The remaining layer modules follow the same layout: `internal/gateway/` (satellite gateway), `internal/orchestrator/` (command orchestrator), `internal/voice/` (voice service), `internal/interpretation/` (interpretation service), `internal/slm/` (SLM runtime adapter), `internal/sherpa/` (voice adapters), and `internal/modelfile/` (model hash verification). Each module keeps its interface and implementation in its own boundary.

## Error handling

- Wrap errors with `fmt.Errorf("...: %w", err)` and context about the operation.
- Do not panic in the command path. A failed stage becomes a spoken error response and a local log entry; the server stays up.
- Every external call (Home Assistant, weather provider) has a timeout. A timeout is an error like any other.
- Validate the model output against the tool catalog before execution. Invalid output never reaches Home Assistant.
- Log errors locally without audio, transcripts, or credentials.

## Security & secrets

- The Home Assistant administrator token comes from configuration or environment variables. Never write it in code or commit it.
- Never log tokens, credentials, audio, or transcripts.
- Validate satellite input: message size, audio format and length, and session state.
- Never execute a tool call that did not pass validation against the tool catalog.
- Never add intents for security and access devices.
- The assistant has no authentication; it assumes a trusted local network and one administrator.

## Patterns to follow

- A service defines the interface it needs; an adapter implements it.
- The orchestrator coordinates stages; services do not call each other.
- One goroutine owns the llama.cpp context and serves all model calls.
- One reader goroutine per satellite; one goroutine per command; an audio queue per satellite.
- Parallel calls only for different devices; timeouts on all external APIs.
- Timer intents are intercepted and handled in Go.
- The prompt cache is stored and restored per satellite with `llama_state_seq_get_data`.

## Patterns to avoid

- Calling a non-adjacent layer or importing adapters from upper layers.
- Services calling other services directly.
- Storing audio or transcripts in logs or on disk.
- Calling the llama.cpp context from more than one goroutine.
- Embedding model files in the binary with `go:embed`; they live in `models/` with SHA-256 verification.
- Adding third-party dependencies without a clear need.
- Adding Docker to the deployment path.
