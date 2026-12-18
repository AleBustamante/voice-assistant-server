# Testing

> What gets tested, how, and with what tooling, including what must be covered before a change counts as done. It covers testing philosophy and setup — not a log of the tests that currently exist.

## Philosophy

Unit tests cover deterministic logic: tool catalog validation, mapping tool calls to Home Assistant requests, timer interception, prompt building and config parsing. Integration tests are real end-to-end tests: they use a Home Assistant demo instance in Docker and real audio recordings, with no fake servers, stubs, or drivers. Hardware end-to-end tests and model accuracy evaluation (the frozen 1,182-example test set) are separate evaluations, not automated tests.

## Tooling

Go standard `testing` package. No test framework or assertion library is added unless a clear need appears. The race detector can be used for concurrency-sensitive changes.

The integration tests live under `tests/integration/`, guarded by the `integration` build tag. The test starts a real pinned Home Assistant container, loads real audio recordings, starts the full server binary, sends the audio to the server as a satellite does, and checks the Home Assistant state change and the response PCM audio. Docker is used only for this test environment; it is not part of the deployment.

Test fixtures are static Spanish recordings under `tests/integration/testdata/audio/` (16 kHz, 16-bit mono WAV). They are test inputs, not runtime audio. Runtime command and response audio is never logged or written to disk. Captured server and Home Assistant logs stay in temporary files for failure diagnostics and are removed on cleanup.

## Levels of coverage expected

- New logic in services, catalog, timer handling, prompt splitting or caching, demo event formatting, or Home Assistant mapping needs unit tests. Demo log tests check that no transcript or response text is formatted.
- Bug fixes include a regression test only when the bug was found after the code was already approved. A bug that was obvious while the code was being written needs no regression test, unless it is particularly complex to detect.
- Home Assistant API and voice flow tests use the Docker integration test under `tests/integration/`. For a manual check, use [`docs/dev/how-to/run-manual-voice-test.md`](../docs/dev/how-to/run-manual-voice-test.md).
- Model accuracy is checked only with the evaluation procedure, not with unit tests.

## Running tests

Run `go test ./...` from the repository root. It runs only unit tests and needs no Docker, native libraries, models, or audio fixtures.

Run the Docker integration tests with:

```bash
scripts/run-integration-test.sh
```

or directly with:

```bash
go test -tags integration ./tests/integration -v
```

The integration suite needs Docker, the pinned Home Assistant image, the full server binary, `models/`, and the four WAV fixtures. See [`docs/dev/how-to/run-integration-test.md`](../docs/dev/how-to/run-integration-test.md).
