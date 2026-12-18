# Run the live demo

This guide runs a presentation demo of the real server, models, and a persistent Home Assistant demo instance. The server preloads the prompt for satellite `salon`, logs readable Spanish events with stage timings, and returns Piper TTS audio. A terminal satellite client records with one key and plays the spoken response. Home Assistant stays open in the browser.

Docker is used only for this demo environment. It is not part of the deployment.

## Prerequisites

- Docker installed and the Docker daemon running. `scripts/run-demo.sh` pulls the pinned Home Assistant image if it is missing.
- The full server binary at `bin/voice-assistant-server`, built with [`build-full-server.md`](build-full-server.md).
- Model files under `models/`: `slm.gguf`, `vad.onnx`, `stt/`, and `tts/`.
- `arecord`, `aplay`, and `stty` (ALSA tools) for the terminal satellite. Use `DEMO_MIC_DEVICE` and `DEMO_SPEAKER_DEVICE` to select a capture or playback device.
- A working microphone and speakers. The demo needs no GPU.

## First run and setup

```bash
scripts/run-demo.sh
```

The script checks prerequisites, runs `go run ./cmd/demo-setup`, builds the client if needed, starts the server with `-demo`, and launches the client in the foreground.

`cmd/demo-setup`:

- Starts or reuses the persistent container `voice-assistant-demo-ha` on `127.0.0.1:8123`. State and configuration live under `.demo/homeassistant/` and are ignored by git.
- Onboards Home Assistant once with local demo credentials and creates a long-lived token. The token is stored only in `.demo/config.json` with mode 0600 and is never printed.
- Configures four exposed entities in area `Sala`, with names `Luz de la sala`, `Enchufe de la sala`, `Cortina de la sala`, and `Ventilador de la sala`, hides all other entities from the conversation assistant, disables the climate entities, and resets their initial states.
- Writes `.demo/config.json` with model checksums, a 10-second home refresh interval, gateway `127.0.0.1:8080`, and satellite `salon` in area `Sala`.

The browser URL is `http://127.0.0.1:8123`. The runner prints the local username and password. These credentials are local-only.

## Terminal controls

The client connects to `ws://127.0.0.1:8080/ws?satellite=salon` and retries while the server finishes loading models.

| Key | Action |
|---|---|
| Space | Start recording, or stop recording and send the audio. |
| `q` | Exit. |
| Ctrl+C | Stop the client, restore the terminal, and stop the server. Home Assistant stays running. |

The client shows clear states: waiting for the server, ready, recording, processing, playing the response, and errors. Recording stops at `DEMO_MAX_SECONDS` (default 30 seconds). Audio stays in memory only: the client writes no temporary files and logs no samples.

## Log lines

Server lines start with `[demo]`; client lines start with `[cliente]`. Example server flow for one command:

```text
[demo] Home Assistant en http://127.0.0.1:8123
[demo] caché de prompt precargada para «salon»: 4 entidades (12.34s)
[demo] servidor listo: 25 herramientas, 1 satélites, gateway 127.0.0.1:8080
[demo] comando recibido en «salon»
[demo] voz reconocida (1.23s)
[demo] comando interpretado: encender Luz de la sala (caché reutilizada, 0.45s)
[demo] acción ejecutada: encender Luz de la sala (0.12s)
[demo] respuesta de voz generada (0.36s)
[demo] comando terminado en 2.21s
```

Demo logs never include raw audio, transcripts, raw model output, response text, home snapshots, or tokens. Negative requests show `respuesta breve sin acción`; silence shows `sin voz detectada`.

## Check prompt cache regeneration

The server refreshes exposed entities and areas every 10 seconds in the demo configuration, and immediately on `SIGHUP`.

1. In the Home Assistant browser UI, expose another entity to the conversation assistant, hide one of the four demo entities, or change an area name.
2. Wait up to 10 seconds, or send `kill -HUP <server-pid>`.
3. The log shows `[demo] contexto actualizado (N entidades); caché de prompt regenerada para «salon» (...)`.
4. The next command uses the new context and reports `caché reutilizada` only after the regeneration finished.

A refresh with unchanged content does not regenerate the cache.

## Privacy rules

- Audio, transcripts, model output, response text, and home context stay on the local machine.
- No audio or transcript is written to logs, `.demo/`, or the repository.
- The Home Assistant token stays in `.demo/config.json` with mode 0600; never commit `.demo/`.
- The demo Home Assistant configuration loads only local components (`homeassistant`, `http`, `api`, `websocket_api`, `intent`, `conversation`, `config`, `onboarding`, `frontend`, `lovelace`, and `demo`).

## Cleanup

On Ctrl+C the runner stops the server and client and leaves Home Assistant running in its container. To stop Home Assistant too:

```bash
scripts/stop-demo.sh
```

The script stops and removes only the `voice-assistant-demo-ha` container and keeps `.demo/` for reuse. To start clean, stop the container and remove `.demo/` (some files are owned by the container user, so remove them from inside the container or with appropriate permissions).
