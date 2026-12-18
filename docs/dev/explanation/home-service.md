# Home Service

The home service (`internal/homeservice`) keeps a valid snapshot of the entities and areas exposed by Home Assistant, and executes validated tool calls against Home Assistant. It consumes the `home.Service` interface implemented by the Home Assistant adapter (`internal/homeassistant`).

## Snapshot and refresh

- A refresh reads exposed entities and areas. It replaces the snapshot only if both reads succeed.
- `home.Entity` holds `ID`, `Domain`, `FriendlyName`, and `Area` (area name, empty if the entity has no area). `home.Area` holds `ID` and `Name`.
- Exposed entities come from the WebSocket command `homeassistant/expose_entity/list`, filtered to entities exposed to the conversation assistant.
- Friendly names and entity areas come from one REST `/api/template` query over all states, joined with the exposed entity list by entity ID. The query uses `state_attr(entity_id, 'friendly_name')` and `area_name(entity_id)`.
- A snapshot has a generation number that increases on every successful refresh, even when the content is equal.
- A failed refresh logs the error and keeps the previous valid snapshot. At startup, `cmd/server` calls `Reload` synchronously and stops if the first refresh fails; a later failed refresh keeps the previous valid snapshot.
- Refresh runs on the timer set by `home.refresh_interval_seconds` (default 300 seconds), on manual reload, and once at the start of `Run` when no refresh has happened yet. Manual reload is triggered by `SIGHUP` in `cmd/server`.
- After the first snapshot, `cmd/server` preloads the prompt cache for every satellite before the gateway accepts connections and regenerates it when `Changes()` signals new content.
- `Changes()` returns a channel that receives a signal when a refresh replaces the snapshot with different content. The channel holds one pending signal, so a slow reader does not block the refresh.

## Tool call execution

- `Execute(ctx, calls)` validates the whole batch against the tool catalog before any call leaves the server. If one call is invalid or is a timer tool, the whole batch fails and nothing is sent to Home Assistant.
- Execution returns one result per call, in input order. One failed call does not cancel the others.
- Calls are grouped by target. The target is the `name` argument, trimmed and case-insensitive. Calls with the same target run in sequence. Calls with different targets run in parallel. Calls with no `name` share one empty target and run in sequence, which is the safe default for date, time, weather, and list intents.
- Time limits come from the Home Assistant adapter HTTP and WebSocket timeouts. The service adds no timeout setting.

## Manual reload

`SIGHUP` is the manual reload trigger. It suits a server run from a terminal or a service manager. If the owner wants another trigger, add it in `cmd/server` and call `Reload(ctx)`; the service logic does not change.
