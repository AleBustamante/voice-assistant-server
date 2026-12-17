# Satellite gateway protocol

The satellite gateway exposes a WebSocket endpoint for satellites. Each command is one binary request message and one binary response message. The connection stays open for more commands.

## Endpoint

```text
ws://<host>:<port>/ws?satellite=<id>
```

`<id>` must match a satellite configured in `satellites`. The server rejects an unknown satellite before the WebSocket upgrade and logs the rejection without payload data.

## Audio format

Both directions use signed 16-bit little-endian mono PCM at 16 kHz.

## Request

- One binary WebSocket message with the complete PCM command.
- The payload must be non-empty, have an even byte length, and fit in `gateway.max_audio_seconds * 16000 * 2` bytes.
- A text message, an empty payload, an odd-length payload, or a payload above the maximum closes the connection with policy violation. Nothing is processed and no payload content is logged.

## Response

- One binary WebSocket message with the response audio in the same PCM format.
- Commands from the same satellite run one at a time in arrival order. The response for one command is written before the next command starts.
- When a command fails after voice synthesis itself fails, the server closes the connection with internal error.

## Data handling

The gateway does not write audio, transcripts, or model output to logs or disk. Operational logs contain only the satellite ID and the validation or stage error.
