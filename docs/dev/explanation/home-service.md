# Home Service

The home service (`internal/homeservice`) keeps a valid snapshot of the entities and areas exposed by Home Assistant, and executes validated tool calls against Home Assistant. It consumes the `home.Service` interface implemented by the Home Assistant adapter (`internal/homeassistant`).

## Snapshot and refresh

- A refresh reads exposed entities and areas. It replaces the snapshot only if both reads succeed.
- A snapshot has a generation number that increases on every successful refresh, even when the content is equal.
- A failed refresh logs the error and keeps the previous valid snapshot. At startup, a failed first refresh leaves an empty snapshot; the service retries on the next periodic refresh or manual reload.
- Refresh runs at start, on the timer set by `home.refresh_interval_seconds` (default 300 seconds), and on manual reload. Manual reload is triggered by `SIGHUP` in `cmd/server`.
- `Changes()` returns a channel that receives a signal when a refresh replaces the snapshot with different content. The channel holds one pending signal, so a slow reader does not block the refresh. The interpretation service will use this signal to regenerate prompt caches.

## Tool call execution

- `Execute(ctx, calls)` validates the whole batch against the tool catalog before any call leaves the server. If one call is invalid or is a timer tool, the whole batch fails and nothing is sent to Home Assistant.
- Execution returns one result per call, in input order. One failed call does not cancel the others.
- Calls are grouped by target. The target is the `name` argument, trimmed and case-insensitive. Calls with the same target run in sequence. Calls with different targets run in parallel. Calls with no `name` share one empty target and run in sequence, which is the safe default for date, time, weather, and list intents.
- Time limits come from the Home Assistant adapter HTTP and WebSocket timeouts. The service adds no timeout setting.

## Current limitations

These limitations are known and must be handled by the interpretation/prompt plan before it can build a full home context:

- `home.Entity` has only `ID` and `Domain`, and `home.Area` has only `ID` and `Name`. The adapter does not read entity friendly names.
- The adapter does not read which area each entity belongs to. The snapshot cannot tell "the lights in the living room" from "all lights".
- The snapshot stores the entity and area slices directly so that adding fields is a small change, but the adapter queries must be extended first (`ExposedEntities` over WebSocket and `Areas` over REST `/api/template`).
- `SIGHUP` is the manual reload trigger. It suits a server run from a terminal or a service manager. If the owner wants another trigger, add it in `cmd/server` and call `Reload(ctx)`; the service logic does not change.
