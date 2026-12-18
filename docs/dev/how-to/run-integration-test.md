# Run the integration test

This guide runs the real end-to-end integration tests. The tests start a Home Assistant demo instance in Docker, start the full server binary, send recorded Spanish commands over the satellite WebSocket, and check both the Home Assistant state and the response PCM audio.

The tests use the `integration` build tag, so the default `go test ./...` does not run them. Docker, the native server binary, models, and audio recordings are needed only when the tag is used.

## Prerequisites

- Docker installed and the Docker daemon running.
- The pinned Home Assistant image present locally:

```bash
docker pull ghcr.io/home-assistant/home-assistant:stable@sha256:24e541ddae5818bf8eb27898b9ba00d0c344a655aa5097e9e9bd4b19356be847
```

- The full server binary at `bin/voice-assistant-server`, built as described in [`build-full-server.md`](build-full-server.md).
- Model files under `models/`: `slm.gguf`, `vad.onnx`, `stt/`, and `tts/`.
- The four audio fixtures under `tests/integration/testdata/audio/`.
- No GPU is needed. The tests use CPU-only inference.

## Record the audio fixtures

The tests use static WAV recordings committed under `tests/integration/testdata/audio/`. Every file must be 16 kHz, 16-bit little-endian mono PCM WAV. The test reads the WAV header, strips it, and sends the raw PCM; do not convert these files to `.pcm`.

The four fixtures are:

| File | Spoken content |
|---|---|
| `light_on.wav` | "enciende la luz de la sala" |
| `light_off.wav` | "apaga la luz de la sala" |
| `nonexistent_device.wav` | "enciende el horno" |
| `no_speech.wav` | 2–4 seconds of room silence, no speech |

Record in a quiet room, in Spanish, with a clear voice. Keep each command recording about 2–5 seconds, with a short pause before and after the phrase. Speak the exact phrase; the model and the speech recognizer use the words.

With ALSA, record directly to the fixture directory:

```bash
arecord -f S16_LE -r 16000 -c 1 -d 5 tests/integration/testdata/audio/light_on.wav
arecord -f S16_LE -r 16000 -c 1 -d 5 tests/integration/testdata/audio/light_off.wav
arecord -f S16_LE -r 16000 -c 1 -d 5 tests/integration/testdata/audio/nonexistent_device.wav
arecord -f S16_LE -r 16000 -c 1 -d 3 tests/integration/testdata/audio/no_speech.wav
```

For `no_speech.wav`, stay silent for the whole recording.

If you record with a phone or another recorder, convert the file with `ffmpeg`:

```bash
ffmpeg -y -i command.m4a -ar 16000 -ac 1 -c:a pcm_s16le tests/integration/testdata/audio/light_on.wav
```

With `sox`:

```bash
sox command.wav -r 16000 -c 1 -b 16 -e signed-integer tests/integration/testdata/audio/light_on.wav
```

Check every file before running the tests:

```bash
for f in tests/integration/testdata/audio/*.wav; do
	ffprobe -v error -show_entries stream=codec_name,sample_rate,channels -of default=nw=1 "$f"
done
```

The output must show `codec_name=pcm_s16le`, `sample_rate=16000`, and `channels=1` for each file. The suite rejects any other format and names the bad file.

These fixtures are generic test commands only. Do not put real home data or personal commands in this directory.

## Run the tests

Use the runner script, which checks every prerequisite and prints a clear error for each missing one:

```bash
scripts/run-integration-test.sh
```

The script runs:

```bash
go test -tags integration ./tests/integration -v
```

You can also run that command directly. Without `-tags integration`, the package has no tests and `go test ./...` skips the suite.

The first run takes several minutes on a 2-core machine: Home Assistant starts in Docker, onboarding runs, the server loads the models, and each command runs the full voice and interpretation path.

## Pinned Home Assistant notes

- The image is pinned to Home Assistant 2026.11.3. The test helper completes all onboarding steps through the authenticated API (`user`, `core_config`, `analytics`, and `integration`); without them the browser frontend cannot finish onboarding.
- Demo entities use `has_entity_name`. The test helper sets areas and friendly names on the entity's device through the device registry, not on the entity registry entry.
- Home Assistant WebSocket command IDs must increase on each connection.
- Home Assistant registers the `/api/onboarding` routes only while onboarding is incomplete. On a reused instance that is already onboarded these routes return 404, so readiness checks use `/api/` (401 when the API is up) and treat 404 from onboarding as done.

## Timeouts

The suite reads these environment variables:

| Variable | Default | Meaning |
|---|---|---|
| `VA_SERVER_BIN` | `bin/voice-assistant-server` | Path to the full server binary, relative to the repository root or absolute. |
| `VA_HA_STARTUP_TIMEOUT` | `180s` | Maximum wait for Home Assistant startup, onboarding, and demo fixture setup. |
| `VA_SERVER_STARTUP_TIMEOUT` | `180s` | Maximum wait for the server readiness log lines. |
| `VA_COMMAND_TIMEOUT` | `120s` | Maximum wait for one command response over WebSocket. |

Values are Go durations such as `300s` or `5m`. Do not lower them to make a slow machine pass; raise them on a 2-core host.

## What the test checks

- The Home Assistant fixture exposes only one demo light and one demo switch, both in the area `Sala`. The server starts and logs `home snapshot refreshed: 2 entities, N areas`, then `prompt cache preloaded for satellite salon`, followed by `startup check ok`.
- `TestTurnLightOnAndOff`: the light starts `off`; sending `light_on.wav` returns non-silent PCM and sets the light `on`; sending `light_off.wav` on the same WebSocket connection returns non-silent PCM and sets it `off`.
- `TestNegativeRequest`: sending `nonexistent_device.wav` returns non-silent PCM and the light stays `off`.
- `TestNoSpeech`: sending `no_speech.wav` returns non-silent PCM and the light stays `off`.
- After the tests, the captured server log contains no Home Assistant token and no fixture transcript text, and the server wrote no runtime audio files.

The response check validates 16 kHz 16-bit mono PCM: non-empty, even length, within the configured maximum, and above a minimum RMS energy. It does not assert exact spoken words.

## Cleanup and privacy

The tests create temporary directories for the Home Assistant configuration and logs and for the server config and logs. They stop and remove the Docker container, and delete the temporary directories at exit, including on failure. Server and Home Assistant logs stay in those temporary files only and never include audio, transcripts, or credentials. Runtime command and response audio is never written to disk.

The audio fixtures under `tests/integration/testdata/audio/` are static repository files and are test inputs, not runtime audio.
