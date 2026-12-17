# Testing

> What gets tested, how, and with what tooling, including what must be covered before a change counts as done. It covers testing philosophy and setup — not a log of the tests that currently exist.

## Philosophy

Unit tests cover deterministic logic: tool catalog validation, mapping tool calls to Home Assistant requests, timer interception, prompt building and config parsing. Integration tests are real end-to-end tests: they use a Home Assistant demo instance in Docker and real audio recordings, with no fake servers, stubs, or drivers. Hardware end-to-end tests and model accuracy evaluation (the frozen 1,182-example test set) are separate evaluations, not automated unit tests.

## Tooling

Go standard `testing` package. No test framework or assertion library is added unless a clear need appears. The race detector can be used for concurrency-sensitive changes.

The integration tests need a Home Assistant demo instance in Docker and real audio recordings. The test starts the instance, loads the audio, sends it to the server as a satellite does, and checks the Home Assistant call and the response audio. Docker is used only for this test environment; it is not part of the deployment.

These integration tests are not created now. Create them when the server has a basic end-to-end behavior. Until then, unit tests are enough. Do not add integration stubs or drivers for this test in advance. When the server reaches a basic end-to-end behavior, remind the owner that the integration test can start.

## Levels of coverage expected

- New logic in services, catalog, timer handling, or Home Assistant mapping needs unit tests.
- Bug fixes include a regression test only when the bug was found after the code was already approved. A bug that was obvious while the code was being written needs no regression test, unless it is particularly complex to detect.
- Home Assistant API and voice flow tests use the Docker integration test described above once it exists. Before that, use the manual voice test in [`docs/dev/how-to/run-manual-voice-test.md`](../docs/dev/how-to/run-manual-voice-test.md).
- Model accuracy is checked only with the evaluation procedure, not with unit tests.

## Running tests

Run `go test ./...` from the repository root. The Docker integration tests with real audio recordings are not created yet; create them when the server has a basic end-to-end behavior and remind the owner then.
