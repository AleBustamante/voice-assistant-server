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
| `models.slm` | no | empty | Path to the SLM GGUF file. Unused until the SLM plan. |
| `models.vad` | no | empty | Path to the VAD model. Unused until the voice plan. |
| `models.stt` | no | empty | Path to the STT model directory. Unused until the voice plan. |
| `models.tts` | no | empty | Path to the TTS model directory. Unused until the voice plan. |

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

## Start command

`go run ./cmd/server -config config.json` loads the configuration and the tool catalog, checks the catalog SHA-256, starts the home service refresh loop, and runs until `SIGINT` or `SIGTERM`. Send `SIGHUP` to reload the home snapshot immediately. The command orchestrator, voice pipeline, and satellite gateway arrive in later plans.
