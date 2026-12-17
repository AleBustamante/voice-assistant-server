# Run a manual voice test

This guide runs one voice command through the full server and checks the result in Home Assistant. It assumes the full server binary is built, the models are in `models/`, and a Home Assistant instance with the chosen entities exposed to the conversation assistant is running.

Audio format on the gateway is raw signed 16-bit little-endian mono PCM at 16 kHz. A WAV file has a header and must be converted to raw PCM before it is sent.

## 1. Prepare the configuration

Create a `config.json` at the repository root (or outside the repository; it is not committed). Use a long-lived administrator token from Home Assistant and an area name that exists in Home Assistant. The satellite area is used for generic commands such as "enciende las luces".

```json
{
  "home_assistant": {
    "url": "http://127.0.0.1:8123",
    "token": "long-lived-access-token"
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
    "listen": "127.0.0.1:8080"
  },
  "satellites": [
    {"id": "salon", "area": "Sala"}
  ]
}
```

Fill the `sha256-hex` values with the output of:

```bash
sha256sum models/slm.gguf models/vad.onnx \
  models/stt/encoder_model.ort models/stt/decoder_model_merged.ort models/stt/tokens.txt \
  models/tts/es_MX-claude-high.onnx models/tts/tokens.txt
```

The server checks all these hashes at startup and refuses to start on a missing file or mismatch.

## 2. Start the server

Build the full server first, as described in [`build-full-server.md`](build-full-server.md). Then start it from the repository root:

```bash
export LD_LIBRARY_PATH="$PWD/.native/install/llama/lib:$PWD/.native/install/sherpa/lib"
bin/voice-assistant-server -config config.json
```

Wait for these log lines:

```text
home snapshot refreshed: N entities, M areas (generation 1)
startup check ok: Home Assistant http://127.0.0.1:8123, 25 tools loaded, ...
```

If the snapshot has 0 entities, expose the test entities to the conversation assistant in Home Assistant, then send `SIGHUP` to the server (`kill -HUP <pid>`) or restart it. The satellite area must match the area of the entities you want to control.

## 3. Record the command

Record a command in Spanish, for example "enciende la luz de la sala", at 16 kHz, 16-bit mono. Keep the recording under 30 seconds (the default `gateway.max_audio_seconds`). With ALSA:

```bash
arecord -f S16_LE -r 16000 -c 1 -d 5 command.wav
```

With `ffmpeg` or `sox`, record from any microphone and convert to the required format. Check the file:

```bash
ffprobe -v error -show_entries stream=codec_name,sample_rate,channels -of default=nw=1 command.wav
```

It should show `codec_name=pcm_s16le`, `sample_rate=16000`, and `channels=1`. Convert the WAV to raw PCM, which strips the header:

```bash
ffmpeg -y -i command.wav -f s16le -acodec pcm_s16le -ar 16000 -ac 1 command.pcm
```

With `sox`:

```bash
sox command.wav -r 16000 -c 1 -b 16 -e signed-integer -t raw command.pcm
```

Do not send the `.wav` file directly. The server treats the WAV header as audio samples and the command will fail.

## 4. Send the audio and save the response

Save this helper to `/tmp/send-command.py`. It opens one WebSocket connection, sends the PCM file as one binary message, and waits for one binary response:

```python
import asyncio
import pathlib
import sys
import websockets

async def main():
    url, source, target = sys.argv[1:4]
    async with websockets.connect(url, max_size=None) as ws:
        await ws.send(pathlib.Path(source).read_bytes())
        reply = await ws.recv()
        pathlib.Path(target).write_bytes(reply)

asyncio.run(main())
```

Install the WebSocket client once (`python3 -m pip install --user websockets`, or use `uv run --with websockets`). Send the command to the satellite ID from `config.json`:

```bash
python3 /tmp/send-command.py \
  "ws://127.0.0.1:8080/ws?satellite=salon" command.pcm response.pcm
```

The first command with a cold server takes longer while the model and native libraries load; on the 2-core target a command can take about 13 seconds. Wait for the script to return. An unknown satellite returns HTTP 404 before the WebSocket upgrade. An invalid payload closes the connection with policy violation and logs the reason without the audio.

Check that the response has audio and listen to it:

```bash
ls -l response.pcm
ffmpeg -y -f s16le -ar 16000 -ac 1 -i response.pcm response.wav
aplay response.wav
```

The response is raw PCM in the same 16 kHz, 16-bit mono format. Its size must be even and greater than zero. The server should speak a confirmation such as "Hecho" or the Home Assistant response text.

## 5. Check Home Assistant

Use the Home Assistant interface or read the entity state with the REST API before and after sending the command:

```bash
export HA_TOKEN="long-lived-access-token"
export HA_URL="http://127.0.0.1:8123"
curl -s -H "Authorization: Bearer $HA_TOKEN" "$HA_URL/api/states/light.sala"
```

For "enciende la luz de la sala", the `state` of the light must change from `off` to `on`, and the Home Assistant logbook or entity history must show the intent execution. The server logs show no `home execution` error. The server sends the validated tool call to Home Assistant as an intent on `POST /api/intent/handle`; it does not change states directly.

Check these cases:

- **Positive command:** the light state changes and the response audio is non-empty.
- **Nonexistent device:** record a phrase such as "enciende el horno". The response is a short spoken negative answer and no entity state changes.
- **No speech:** record a few seconds of room silence. The response says "No escuché ningún comando." and no entity state changes.

The server does not log audio, transcripts, or model output. Only the satellite ID and stage errors appear in the logs. Keep test recordings outside the repository (for example in `/tmp`) and delete them after the test; do not add real commands or home data to `models/`, `tests/`, or logs.

## Troubleshooting

- `models: ... SHA-256 mismatch`: update the checksum in `config.json` with the file's current `sha256sum`.
- `models: ... model path is empty` or a stub adapter error: build and start with the full binary from [`build-full-server.md`](build-full-server.md) and set `LD_LIBRARY_PATH`.
- `home snapshot refreshed: 0 entities`: expose the entities to the conversation assistant and reload with `SIGHUP`.
- `gateway: satellite ...: rejected audio payload`: verify that the file is raw PCM, has an even size, is non-empty, and is under the configured maximum.
- Connection closes with `command failed`: read the server log line for the failing stage (`voice transcription`, `interpretation`, `home execution`, or `voice synthesis`).
- Unknown satellite: the `satellite` query value must match an `id` in `satellites`.
