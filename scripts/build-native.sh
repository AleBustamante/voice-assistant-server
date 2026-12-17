#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
NATIVE="$ROOT/.native"
SRC="$NATIVE/src"
INSTALL="$NATIVE/install"
BUILD="$NATIVE/build"
JOBS="${JOBS:-$(nproc)}"

LLAMA_CPP_REV="${LLAMA_CPP_REV:-b10330}"
SHERPA_ONNX_REV="${SHERPA_ONNX_REV:-v1.13.8}"

for tool in cmake ninja git pkg-config go; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		echo "missing required tool: $tool" >&2
		exit 1
	fi
done

mkdir -p "$SRC" "$INSTALL" "$BUILD"

fetch_source() {
	local name="$1" url="$2" rev="$3" dest="$SRC/$1"
	if [ ! -d "$dest/.git" ]; then
		git clone "$url" "$dest"
	fi
	git -C "$dest" fetch --all --tags --quiet || true
	git -C "$dest" checkout "$rev"
	echo "source $name at $(git -C "$dest" rev-parse --short HEAD) ($rev)"
}

if [ -n "${LLAMA_CPP_SRC:-}" ]; then
	LLAMA_SRC="$LLAMA_CPP_SRC"
	echo "using llama.cpp source at $LLAMA_SRC ($(git -C "$LLAMA_SRC" rev-parse --short HEAD 2>/dev/null || echo unknown))"
else
	fetch_source "llama.cpp" "https://github.com/ggml-org/llama.cpp.git" "$LLAMA_CPP_REV"
	LLAMA_SRC="$SRC/llama.cpp"
fi

if [ -n "${SHERPA_ONNX_SRC:-}" ]; then
	SHERPA_SRC="$SHERPA_ONNX_SRC"
	echo "using sherpa-onnx source at $SHERPA_SRC ($(git -C "$SHERPA_SRC" rev-parse --short HEAD 2>/dev/null || echo unknown))"
else
	fetch_source "sherpa-onnx" "https://github.com/k2-fsa/sherpa-onnx.git" "$SHERPA_ONNX_REV"
	SHERPA_SRC="$SRC/sherpa-onnx"
fi

# Fetched sources are disposable; remove files that break repository tooling
# (dangling symlinks and Go scripts not needed by the C/C++ builds).
find "$SRC" -xtype l -delete
find "$SRC" -name '*.go' -delete

echo "building llama.cpp ($LLAMA_CPP_REV), jobs=$JOBS"
cmake -S "$LLAMA_SRC" -B "$BUILD/llama" -G Ninja \
	-DCMAKE_BUILD_TYPE=Release \
	-DCMAKE_INSTALL_PREFIX="$INSTALL/llama" \
	-DBUILD_SHARED_LIBS=ON \
	-DGGML_NATIVE=OFF \
	-DGGML_OPENMP=OFF \
	-DLLAMA_BUILD_TESTS=OFF \
	-DLLAMA_BUILD_TOOLS=OFF \
	-DLLAMA_BUILD_EXAMPLES=OFF \
	-DLLAMA_BUILD_SERVER=OFF \
	-DLLAMA_BUILD_APP=OFF
cmake --build "$BUILD/llama" --parallel "$JOBS"
cmake --install "$BUILD/llama"

echo "building sherpa-onnx ($SHERPA_ONNX_REV), jobs=$JOBS"
cmake -S "$SHERPA_SRC" -B "$BUILD/sherpa" -G Ninja \
	-DCMAKE_BUILD_TYPE=Release \
	-DCMAKE_INSTALL_PREFIX="$INSTALL/sherpa" \
	-DBUILD_SHARED_LIBS=ON \
	-DSHERPA_ONNX_ENABLE_C_API=ON \
	-DSHERPA_ONNX_ENABLE_TTS=ON \
	-DSHERPA_ONNX_ENABLE_BINARY=OFF \
	-DSHERPA_ONNX_ENABLE_PYTHON=OFF \
	-DSHERPA_ONNX_ENABLE_TESTS=OFF \
	-DSHERPA_ONNX_BUILD_C_API_EXAMPLES=OFF \
	-DSHERPA_ONNX_ENABLE_WEBSOCKET=OFF \
	-DSHERPA_ONNX_ENABLE_PORTAUDIO=OFF \
	-DSHERPA_ONNX_ENABLE_GPU=OFF \
	-DSHERPA_ONNX_USE_PRE_INSTALLED_ONNXRUNTIME_IF_AVAILABLE=OFF \
	-Ulocation_onnxruntime_header_dir \
	-Ulocation_onnxruntime_lib
cmake --build "$BUILD/sherpa" --parallel "$JOBS"
cmake --install "$BUILD/sherpa"

PC_DIRS="$(find "$INSTALL/llama" "$INSTALL/sherpa" -name '*.pc' -exec dirname {} \; | sort -u | paste -sd: -)"
if [ -z "$PC_DIRS" ]; then
	echo "no pkg-config files installed under $INSTALL" >&2
	exit 1
fi
export PKG_CONFIG_PATH="$PC_DIRS${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"

echo "PKG_CONFIG_PATH=$PKG_CONFIG_PATH"
echo "llama.cpp version: $(pkg-config --modversion llama)"
echo "sherpa-onnx version: $(pkg-config --modversion sherpa-onnx)"
pkg-config --cflags --libs llama sherpa-onnx

for header in "$INSTALL/llama/include/llama.h" "$INSTALL/sherpa/include/sherpa-onnx/c-api/c-api.h"; do
	if [ ! -f "$header" ]; then
		echo "missing installed header: $header" >&2
		exit 1
	fi
done
for lib in libllama.so libsherpa-onnx-c-api.so libonnxruntime.so; do
	if ! find "$INSTALL" -name "$lib" | grep -q .; then
		echo "missing installed library: $lib" >&2
		exit 1
	fi
done

LIB_DIRS="$(pkg-config --variable=libdir llama):$(pkg-config --variable=libdir sherpa-onnx)"
export LD_LIBRARY_PATH="$LIB_DIRS${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"

echo "building Go server"
mkdir -p "$ROOT/bin"
cd "$ROOT"
CGO_ENABLED=1 go build -tags "llama sherpa" -o "$ROOT/bin/voice-assistant-server" ./cmd/server

echo
echo "build complete: $ROOT/bin/voice-assistant-server"
echo "pinned revisions: llama.cpp=$LLAMA_CPP_REV sherpa-onnx=$SHERPA_ONNX_REV"
echo "export PKG_CONFIG_PATH=\"$PC_DIRS\""
echo "export LD_LIBRARY_PATH=\"$LIB_DIRS\""
