# Build the full server

This guide builds CPU-only shared llama.cpp and sherpa-onnx libraries, installs them under `.native/install/`, and links `bin/voice-assistant-server` with the `llama` and `sherpa` build tags.

## Prerequisites

- Go, C/C++ compiler, `cmake`, `ninja`, `git`, and `pkg-config`.
- Network access to fetch the pinned sources, or local checkouts passed through `LLAMA_CPP_SRC` and `SHERPA_ONNX_SRC`.
- No GPU is needed.

Pinned revisions:

- llama.cpp: `b10330`
- sherpa-onnx: `v1.13.8`

## Build with the script

```bash
scripts/build-native.sh
```

The script:

- Fetches or reuses sources under `.native/src/` unless `LLAMA_CPP_SRC` or `SHERPA_ONNX_SRC` is set.
- Builds llama.cpp without tests, tools, examples, server, and app, with `GGML_NATIVE=OFF` and `GGML_OPENMP=OFF`.
- Builds sherpa-onnx with the C API and TTS enabled, and binaries, examples, Python, tests, WebSocket, PortAudio, and GPU disabled. It downloads and installs its own ONNX Runtime instead of using a system copy.
- Installs both into `.native/install/llama` and `.native/install/sherpa`.
- Builds `bin/voice-assistant-server` with `go build -tags "llama sherpa"`.

Use `JOBS` to limit parallelism (default: `nproc`).

## Manual build

```bash
cmake -S <llama.cpp> -B .native/build/llama -G Ninja \
  -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$PWD/.native/install/llama" \
  -DBUILD_SHARED_LIBS=ON -DGGML_NATIVE=OFF -DGGML_OPENMP=OFF \
  -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_TOOLS=OFF -DLLAMA_BUILD_EXAMPLES=OFF \
  -DLLAMA_BUILD_SERVER=OFF -DLLAMA_BUILD_APP=OFF
cmake --build .native/build/llama --parallel
cmake --install .native/build/llama

cmake -S <sherpa-onnx> -B .native/build/sherpa -G Ninja \
  -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$PWD/.native/install/sherpa" \
  -DBUILD_SHARED_LIBS=ON -DSHERPA_ONNX_ENABLE_C_API=ON -DSHERPA_ONNX_ENABLE_TTS=ON \
  -DSHERPA_ONNX_ENABLE_BINARY=OFF -DSHERPA_ONNX_ENABLE_PYTHON=OFF \
  -DSHERPA_ONNX_ENABLE_TESTS=OFF -DSHERPA_ONNX_BUILD_C_API_EXAMPLES=OFF \
  -DSHERPA_ONNX_ENABLE_WEBSOCKET=OFF -DSHERPA_ONNX_ENABLE_PORTAUDIO=OFF \
  -DSHERPA_ONNX_ENABLE_GPU=OFF \
  -DSHERPA_ONNX_USE_PRE_INSTALLED_ONNXRUNTIME_IF_AVAILABLE=OFF
cmake --build .native/build/sherpa --parallel
cmake --install .native/build/sherpa
```

The pkg-config names are `llama` and `sherpa-onnx`. `llama.pc` is installed under the llama prefix (for example `lib/pkgconfig`), and `sherpa-onnx.pc` at the sherpa prefix root. Set `PKG_CONFIG_PATH` to the directories that contain them:

```bash
export PKG_CONFIG_PATH="$PWD/.native/install/llama/lib/pkgconfig:$PWD/.native/install/sherpa"
pkg-config --modversion llama sherpa-onnx
pkg-config --cflags --libs llama sherpa-onnx
CGO_ENABLED=1 go build -tags "llama sherpa" -o bin/voice-assistant-server ./cmd/server
```

## Runtime

The result uses shared glibc libraries. Set `LD_LIBRARY_PATH` to the installed library directories:

```bash
export LD_LIBRARY_PATH="$PWD/.native/install/llama/lib:$PWD/.native/install/sherpa/lib"
ldd bin/voice-assistant-server
bin/voice-assistant-server
```

## Build the SLM GGUF

The SLM is the base `LiquidAI/LFM2.5-350M` model with the LoRA adapter `best/` from `alejandro-bustamante/LFM2.5-350M-finetuned-smart-home`, merged and quantized to Q8_0.

```bash
scripts/build-slm-gguf.sh
```

The script downloads the base model and the adapter, merges the LoRA with `peft` in a temporary virtual environment, converts the merged model with `convert_hf_to_gguf.py` from the llama.cpp source, and writes `models/slm.gguf`. It needs `uv`, `curl`, `git`, a system Python with PyTorch, and the llama.cpp source (pass `LLAMA_CPP_SRC` or use `.native/src/llama.cpp`). It reuses files under `.native/slm-build/`; delete that directory to free disk space or set `WORK_DIR` to another path.

To rebuild from another adapter repository, set `ADAPTER_REPO` and `ADAPTER_SUBDIR`. Run the script again after the source or adapter changes and update the `checksums.slm` value.

## Check without models

With `HA_URL` and `HA_TOKEN` set and no model paths, startup reaches model verification and fails with a model path error such as `models: slm: model path is empty`. That error (instead of a stub-adapter error) confirms that the native libraries loaded.
