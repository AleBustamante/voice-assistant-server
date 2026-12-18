#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

HA_IMAGE="ghcr.io/home-assistant/home-assistant:stable@sha256:24e541ddae5818bf8eb27898b9ba00d0c344a655aa5097e9e9bd4b19356be847"
SERVER_BIN="$ROOT/bin/voice-assistant-server"
CLIENT_BIN="$ROOT/bin/voice-assistant-demo-client"
DEMO_CONFIG="$ROOT/.demo/config.json"

failed=0
fail() {
	echo "error: $*" >&2
	failed=1
}

if ! command -v docker >/dev/null 2>&1; then
	fail "docker no está instalado"
elif ! docker info >/dev/null 2>&1; then
	fail "el servicio de Docker no está activo; inícialo y vuelve a intentar"
elif ! docker image inspect "$HA_IMAGE" >/dev/null 2>&1; then
	echo "descargando la imagen de Home Assistant (puede tardar)..."
	if ! docker pull "$HA_IMAGE"; then
		fail "no se pudo descargar la imagen de Home Assistant"
	fi
fi

if [ ! -x "$SERVER_BIN" ]; then
	fail "no se encontró el servidor completo en $SERVER_BIN; compílalo con scripts/build-native.sh"
fi
for file in models/slm.gguf models/vad.onnx; do
	if [ ! -f "$file" ]; then
		fail "falta el archivo de modelo $file"
	fi
done
for dir in models/stt models/tts; do
	if [ ! -d "$dir" ]; then
		fail "falta el directorio de modelo $dir"
	fi
done
for tool in arecord aplay stty; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		fail "falta la herramienta $tool; instala alsa-utils para grabar y reproducir audio"
	fi
done

if [ "$failed" -ne 0 ]; then
	exit 1
fi

echo "preparando Home Assistant y la configuración de la demo..."
go run ./cmd/demo-setup

if [ ! -x "$CLIENT_BIN" ]; then
	echo "compilando el cliente de satélite..."
	go build -o "$CLIENT_BIN" ./cmd/demo-client
fi

export LD_LIBRARY_PATH="$ROOT/.native/install/llama/lib:$ROOT/.native/install/sherpa/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"

echo
echo "Demo en marcha. Abre http://127.0.0.1:8123 en el navegador."
echo "Usuario de Home Assistant: $(sed -n 's/^[[:space:]]*"username":[[:space:]]*"\([^"]*\)".*/\1/p' .demo/ha-credentials.json | head -1)"
echo "Contraseña: $(sed -n 's/^[[:space:]]*"password":[[:space:]]*"\([^"]*\)".*/\1/p' .demo/ha-credentials.json | head -1)"
echo "En la terminal: Espacio graba / detiene y envía; q sale."
echo

"$SERVER_BIN" -demo -config "$DEMO_CONFIG" &
SERVER_PID=$!

cleanup() {
	trap - EXIT INT TERM
	if kill -0 "$SERVER_PID" 2>/dev/null; then
		kill -TERM "$SERVER_PID" 2>/dev/null || true
		wait "$SERVER_PID" 2>/dev/null || true
	fi
	echo
	echo "El servidor y el cliente se detuvieron."
	echo "Home Assistant sigue abierto en http://127.0.0.1:8123"
	echo "Para detenerlo: scripts/stop-demo.sh"
}
trap cleanup EXIT INT TERM

"$CLIENT_BIN" || true
