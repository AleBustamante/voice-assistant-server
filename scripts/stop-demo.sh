#!/usr/bin/env bash
set -euo pipefail

NAME="voice-assistant-demo-ha"

if ! command -v docker >/dev/null 2>&1; then
	echo "error: docker no está instalado" >&2
	exit 1
fi

if ! docker inspect "$NAME" >/dev/null 2>&1; then
	echo "no hay una instancia de Home Assistant de la demo en ejecución"
	exit 0
fi

docker stop -t 10 "$NAME" >/dev/null 2>&1 || true
docker rm -f "$NAME" >/dev/null 2>&1 || true
echo "Home Assistant de la demo detenido y eliminado; .demo/ se conserva para reutilizarse."
