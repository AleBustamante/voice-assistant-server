# Configuration

Configuration comes from an optional JSON file passed with `-config` and from environment variables. Environment variables override values from the file. The Home Assistant token is never logged and never stored in the repository.

## File

```json
{
  "home_assistant": {
    "url": "http://127.0.0.1:8123",
    "token": "long-lived-access-token",
    "timeout_seconds": 10,
    "websocket_timeout_seconds": 10
  },
  "home": {
    "refresh_interval_seconds": 300
  },
  "models": {
    "slm": "models/slm.gguf",
    "vad": "models/vad.onnx",
    "stt": "models/stt",
    "tts": "models/tts"
  },
  "checksums": {
    "slm": "sha256-hex",
    "vad": "sha256-hex",
    "stt": {
      "encoder_model.ort": "sha256-hex",
      "decoder_model_merged.ort": "sha256-hex",
      "tokens.txt": "sha256-hex"
    },
    "tts": {
      "es_MX-claude-high.onnx": "sha256-hex",
      "tokens.txt": "sha256-hex"
    }
  },
  "gateway": {
    "listen": "127.0.0.1:8080",
    "max_audio_seconds": 30
  },
  "satellites": [
    {"id": "salon", "area": "Sala"}
  ],
  "inference": {
    "threads": 2,
    "context_size": 8192,
    "max_new_tokens": 96
  }
}
```

| Key | Required | Default | Meaning |
|---|---|---|---|
| `home_assistant.url` | yes | none | Base URL of the local Home Assistant instance. Must be `http` or `https`. |
| `home_assistant.token` | yes | none | Home Assistant administrator long-lived access token. |
| `home_assistant.timeout_seconds` | no | 10 | Time limit for each REST request. |
| `home_assistant.websocket_timeout_seconds` | no | 10 | Time limit for the short-lived WebSocket connection. |
| `home.refresh_interval_seconds` | no | 300 | Period between refreshes of the exposed entities and areas. Must be greater than zero. |
| `models.slm` | yes at startup | empty | Path to the SLM GGUF file. |
| `models.vad` | yes at startup | empty | Path to the Silero VAD model file. |
| `models.stt` | yes at startup | empty | Path to the STT model directory (Moonshine v2 or Parakeet). |
| `models.tts` | yes at startup | empty | Path to the Piper TTS model directory. |
| `checksums.slm` | yes at startup | empty | Expected SHA-256 of `models.slm`. |
| `checksums.vad` | yes at startup | empty | Expected SHA-256 of `models.vad`. |
| `checksums.stt` | yes at startup | empty | Map of file name inside `models.stt` to expected SHA-256. |
| `checksums.tts` | yes at startup | empty | Map of file name inside `models.tts` to expected SHA-256. |
| `gateway.listen` | no | `127.0.0.1:8080` | WebSocket listen address. |
| `gateway.max_audio_seconds` | no | 30 | Maximum command duration. The maximum payload is `max_audio_seconds * 16000 * 2` bytes. |
| `satellites` | no | empty | List of satellites with `id` and Home Assistant `area` name. IDs must be unique. |
| `inference.threads` | no | 2 | Thread count for llama.cpp and sherpa-onnx. |
| `inference.context_size` | no | 8192 | llama.cpp context size in tokens. |
| `inference.max_new_tokens` | no | 96 | Maximum generated tokens for one completion. |

Unknown keys in the file are rejected.

## Environment variables

| Variable | Overrides |
|---|---|
| `HA_URL` | `home_assistant.url` |
| `HA_TOKEN` | `home_assistant.token` |
| `HA_TIMEOUT_SECONDS` | `home_assistant.timeout_seconds` |
| `HA_WEBSOCKET_TIMEOUT_SECONDS` | `home_assistant.websocket_timeout_seconds` |
| `HOME_REFRESH_INTERVAL_SECONDS` | `home.refresh_interval_seconds` |
| `MODEL_SLM_PATH` | `models.slm` |
| `MODEL_VAD_PATH` | `models.vad` |
| `MODEL_STT_PATH` | `models.stt` |
| `MODEL_TTS_PATH` | `models.tts` |
| `MODEL_SLM_SHA256` | `checksums.slm` |
| `MODEL_VAD_SHA256` | `checksums.vad` |
| `MODEL_STT_SHA256` | `checksums.stt` (JSON object) |
| `MODEL_TTS_SHA256` | `checksums.tts` (JSON object) |
| `GATEWAY_LISTEN` | `gateway.listen` |
| `GATEWAY_MAX_AUDIO_SECONDS` | `gateway.max_audio_seconds` |
| `SATELLITES` | `satellites` (JSON array) |
| `SLM_THREADS` | `inference.threads` |
| `SLM_CONTEXT_SIZE` | `inference.context_size` |
| `SLM_MAX_NEW_TOKENS` | `inference.max_new_tokens` |

## Model verification

At startup the server checks every configured model file with SHA-256 before loading any library. A missing file or a hash mismatch stops the server with an error that names the model path or the mismatch. Model files live in `models/` and are never embedded in the binary.

The STT directory must contain either `encoder_model.ort` and `decoder_model_merged.ort` (Moonshine v2) or `encoder*.onnx`, `decoder*.onnx`, and `joiner*.onnx` (Parakeet), plus `tokens.txt` in both cases. The TTS directory must contain one `.onnx` file, `tokens.txt`, and `espeak-ng-data/`.

## Build and start command

The native adapters for llama.cpp and sherpa-onnx are guarded by build tags. The default build compiles and runs unit tests without the native libraries, and startup reports a clear error. To build the full server, link against local shared builds:

```text
go build -tags "llama sherpa" ./cmd/server
```

The llama.cpp adapter uses `pkg-config: llama`; the sherpa-onnx adapter uses `pkg-config: sherpa-onnx`. Use `CGO_CFLAGS` and `CGO_LDFLAGS` when the local builds do not install pkg-config files. The local result links against shared glibc libraries and needs `LD_LIBRARY_PATH` at runtime. See [`docs/dev/how-to/build-full-server.md`](../how-to/build-full-server.md) for the build script, pinned revisions, and library paths.

`go run ./cmd/server -config config.json` loads the configuration and the tool catalog, verifies the catalog SHA-256 and model hashes, takes the first home snapshot synchronously, preloads the prompt cache for every configured satellite, starts the home service refresh loop and the WebSocket gateway, and runs until `SIGINT` or `SIGTERM`. A failed first snapshot or prompt preload stops startup with a clear error. Send `SIGHUP` to reload the home snapshot immediately; when the exposed entities or areas change, the server regenerates the prompt cache for every satellite.

## Server flags

| Flag | Meaning |
|---|---|
| `-config path` | Optional JSON configuration file. Environment variables override it. |
| `-demo` | Print readable Spanish demo events (stage names, durations, cache state, action summaries) instead of technical logs. Logs still contain no audio, transcripts, model output, response text, or tokens. |

## Demo client environment variables

`cmd/demo-client` reads these optional variables:

| Variable | Default | Meaning |
|---|---|---|
| `DEMO_SATELLITE_WS` | `ws://127.0.0.1:8080/ws?satellite=salon` | Gateway WebSocket URL for the satellite. |
| `DEMO_MIC_DEVICE` | system default | ALSA capture device passed to `arecord -D`. |
| `DEMO_SPEAKER_DEVICE` | system default | ALSA playback device passed to `aplay -D`. |
| `DEMO_MAX_SECONDS` | `30` | Maximum recording duration before the client sends the audio. |
| `DEMO_CONNECT_TIMEOUT` | `5m` | Maximum wait for the server to accept connections. |
| `DEMO_RESPONSE_TIMEOUT` | `120s` | Maximum wait for one command response. |

See [`docs/dev/how-to/run-demo.md`](../how-to/run-demo.md) for the full demo flow.
