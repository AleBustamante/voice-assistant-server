#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

HA_IMAGE="ghcr.io/home-assistant/home-assistant:stable@sha256:24e541ddae5818bf8eb27898b9ba00d0c344a655aa5097e9e9bd4b19356be847"
BIN="${VA_SERVER_BIN:-$ROOT/bin/voice-assistant-server}"

failed=0
fail() {
	echo "error: $*" >&2
	failed=1
}

if ! command -v docker >/dev/null 2>&1; then
	fail "docker is not installed"
elif ! docker info >/dev/null 2>&1; then
	fail "the Docker daemon is not running; start Docker and try again"
elif ! docker image inspect "$HA_IMAGE" >/dev/null 2>&1; then
	fail "Home Assistant image is not present locally; run: docker pull $HA_IMAGE"
fi

if [ ! -x "$BIN" ]; then
	fail "server binary not found at $BIN; build it with scripts/build-native.sh or set VA_SERVER_BIN"
fi
for file in models/slm.gguf models/vad.onnx; do
	if [ ! -f "$file" ]; then
		fail "model file $file is missing"
	fi
done
for dir in models/stt models/tts; do
	if [ ! -d "$dir" ]; then
		fail "model directory $dir is missing"
	fi
done
for name in light_on light_off nonexistent_device no_speech; do
	file="tests/integration/testdata/audio/$name.wav"
	if [ ! -f "$file" ]; then
		fail "audio fixture $file is missing; see docs/dev/how-to/run-integration-test.md to record it"
	fi
done

if [ "$failed" -ne 0 ]; then
	exit 1
fi

exec go test -tags integration ./tests/integration -v "$@"
