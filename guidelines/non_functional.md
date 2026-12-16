# Non-functional requirements

> The qualities the system must meet beyond what it does — performance, security, compliance, availability and the like — stated as targets and rules the code must respect. It does not say how they are achieved (`architecture.md`, `code_style.md`) nor how testing works in general (`testing.md`). It exists only if such requirements matter to the project, and only the categories that matter appear in it.

## Privacy

- No audio, transcript, or home context leaves the local network during command processing. The only exception is the weather query, which carries no other command data.
- Audio is sent by the satellite only after wake-word detection.
- Audio is never stored on disk or in logs. All logs stay on the server.
- Interpretation runs on the local server. Do not add cloud interpretation.

## Performance

- STT, SLM inference, and TTS run in the same process. Only the satellite audio transfer uses the network before Home Assistant calls.
- The system prompt (tools and home context) is processed once per satellite and restored for each command. It is regenerated only when entities change.
- One goroutine owns the llama.cpp context. Calls to different devices can run in parallel; calls to the same device run in sequence.
- Every external API call has a time limit.
- Memory: the server with the default models fits in 4 GB RAM on a 2-core CPU-only machine. 8 GB needs owner approval. No GPU.
- Latency: measure and report each stage during evaluation. No numeric target is fixed yet.

## Reliability

- If a stage fails (Home Assistant unavailable, weather provider timeout, invalid model output), the server gives a spoken error response, logs the event locally, and keeps running.
- Model output never reaches Home Assistant before validation against the tool catalog.
- A failed entity refresh does not delete the previous valid catalog; the server retries on the next periodic refresh or manual reload.
- The server works with one or more satellites and handles each satellite independently.

## Maintainability

- The STT engine, TTS engine, SLM runtime, and Home Assistant client can be replaced behind their service interfaces without changing the other modules.
- A new model version (new fine-tune) is installed by changing files in `models/` and configuration, with no code change.
