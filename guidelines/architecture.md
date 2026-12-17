# Architecture

> The intended architecture of this system — the structure to build toward and maintain — plus the project's canonical vocabulary. It is a standing document of intent: it changes when the target architecture or the vocabulary changes, not with every feature. It does not describe the current implementation (that is `docs/dev/explanation/`) nor how code is written (`code_style.md`). Disagreements between code, `docs/` and `guidelines/` are resolved as in `guidelines/documentation.md`.

## Components

The system has two deployment units: the satellite and the server application. The satellite firmware is outside this repository.

- **Satellite (outside this repository):** ESP32-S3 device in a room. It detects the wake word, records the command, sends audio to the server, and plays the response. It knows no home state and does not interpret commands.
- **Server application:** one Go binary on the home server. It is a modular monolith organized in four layers plus cross-cutting elements:
  - **Layer 1 — Access:**
    - **Satellite gateway:** WebSocket endpoint that receives audio from satellites and returns response audio. It associates each satellite with its area and keeps an audio queue per satellite.
  - **Layer 2 — Orchestration:**
    - **Command orchestrator:** runs the stages of a command in order, moves data between them, and decides what to do when a stage fails. It is the only module that knows the flow order.
  - **Layer 3 — Services:**
    - **Voice service:** turns audio into text (STT) and response text into audio (TTS).
    - **Interpretation service:** builds the home context, invokes the SLM, and validates its output against the tool catalog.
    - **Home service:** gets exposed entities and areas from Home Assistant and executes validated tool calls.
  - **Layer 4 — Adapters:**
    - **STT engine, TTS engine, SLM runtime, Home Assistant API:** concrete implementations of the chosen technologies. Each implements the interface defined by the service that uses it.
  - **Cross-cutting:** tool catalog, configuration, and local event log.

## Boundaries

- Each layer calls only the layer directly below it.
- Services are decoupled and do not know each other.
- Adapters implement the interface that the consuming service defines. A service depends on the interface, not on the adapter.
- The orchestrator owns the order of the flow and failure handling. No other module knows the sequence of stages.
- The satellite owns wake-word detection, audio capture, and playback. It does not interpret, validate, or hold home state.
- The server application owns audio processing, interpretation, validation, timers, and response generation.
- Home Assistant owns IoT communication (Zigbee, Z-Wave, and other protocols). The server never talks to devices directly.
- The server handles a timer only if it intercepts the timer tool call. Home Assistant handles every other intent.

## Data flow

1. The satellite detects the wake word and sends 16 kHz, 16-bit mono PCM audio to the gateway over WebSocket.
2. The gateway identifies the satellite and its area and passes the audio to the orchestrator.
3. The orchestrator calls the voice service. VAD detects speech and STT returns the transcript.
4. The orchestrator calls the interpretation service. It builds the home context and the system prompt, restores the cached prompt state for that satellite, and invokes the SLM.
5. The interpretation service validates the tool calls in the model output against the tool catalog. If the output is text (negative request), the flow goes to step 7.
6. The orchestrator runs the validated calls through the home service. A timer call is handled by the server itself. Other calls go to the Home Assistant REST intents API. Calls to different devices can run in parallel.
7. The orchestrator builds the response text and calls the voice service to synthesize it.
8. The gateway returns the response audio to the satellite over the same WebSocket connection.

## Data & persistence

- No database. Configuration lives in a configuration file and environment variables (Home Assistant URL and token, satellite areas, model paths, and similar).
- Model files live in `models/` and are verified with SHA-256. They are never embedded in the binary.
- Logs are local and never contain audio or credentials.
- No audio is stored on disk or in logs.
- The server keeps in memory a cached prompt state per satellite. It is regenerated when the entities change.

## External dependencies

- **Home Assistant (local API):** executes intents over REST; provides areas through REST `/api/template` and exposed entities through WebSocket `homeassistant/expose_entity/list`. The assistant uses the local API only.
- **llama.cpp:** runs the quantized LFM2.5-350M GGUF model through a cgo wrapper in the same process.
- **sherpa-onnx (Go API):** Silero VAD, Moonshine base (Spanish, quantized) for STT, and a Piper Mexican Spanish voice for TTS. Parakeet TDT 0.6B v3 int8 remains supported as an alternative STT layout.
- **`coder/websocket`:** WebSocket server for the satellite gateway.
- **Weather provider:** third-party service for the weather intent. Only the weather query is sent; no other command data is sent.

## Key constraints

- One goroutine owns the llama.cpp context. All model calls go through it.
- One reader goroutine per satellite and one goroutine per command.
- Calls to different devices can run in parallel. Calls to the same device run in sequence. Every external API call has a time limit.
- Each satellite has an audio queue.
- Prompt cache: the system message (about 4,000 tokens with tools and home context) is processed once per satellite, saved with `llama_state_seq_get_data`, and restored for each command. It is regenerated when the entities change. LFM2.5 is a hybrid model and does not support trimming the state.
- The binary is static with musl if feasible; otherwise it uses static libraries on glibc.
- No third-party server receives audio, transcript, or home context during command processing.

## Glossary

Use these terms in code identifiers, in `docs/` and in plans. When a term is missing or ambiguous, add it here before choosing a name.

| Term | Meaning in this project | Notes |
|---|---|---|
| Satellite | ESP32-S3 device in a room that detects the wake word, records audio, and plays the response. | Outside this repository. Associated with one area. |
| Command | One user voice request, processed from audio to spoken response. | Handled by one orchestrator run. |
| Tool call | A structured invocation generated by the SLM: a tool name with arguments. | Validated against the tool catalog before execution. |
| Tool catalog | The fixed set of 25 native Home Assistant intents with their schemas and descriptions. | Included in the system prompt. |
| Intent | A native Home Assistant command handler executed through its API. | The only way the server acts on Home Assistant. |
| Entity | An object in Home Assistant that represents a device or sensor (light, switch, cover, fan, climate, and similar). | Do not use "device" for an entity; reserve "device" for physical hardware. |
| Area | A room or zone in Home Assistant. | Each satellite is associated with one area. Generated by Home Assistant itself, not by the assistant's configuration. |
| Home context | The text description of the entities and areas exposed by Home Assistant. | Part of the system prompt. |
| Negative request | A command whose correct answer is a short text and no tool call. | Types: nonexistent, out-of-scope, ambiguous, unsupported. |
| Prompt cache | The saved state of the processed system prompt for a satellite. | Restored for each command; regenerated when entities change. |

**Terms to avoid:** "device" as a synonym of entity. Say "entity" for Home Assistant objects and "device" only for physical hardware.
