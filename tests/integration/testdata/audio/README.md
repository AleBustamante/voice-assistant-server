# Integration audio fixtures

Static test recordings for the Docker integration tests. All files are 16 kHz,
16-bit little-endian mono PCM WAV. The tests strip the WAV header and send raw
PCM.

| File | Spoken content |
|---|---|
| `light_on.wav` | "enciende la luz de la sala" |
| `light_off.wav` | "apaga la luz de la sala" |
| `nonexistent_device.wav` | "enciende el horno" |
| `no_speech.wav` | 2–4 seconds of room silence, no speech |

See [`docs/dev/how-to/run-integration-test.md`](../../../../docs/dev/how-to/run-integration-test.md)
for recording and conversion commands.
