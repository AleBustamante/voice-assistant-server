#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="${WORK_DIR:-$ROOT/.native/slm-build}"
OUT="${OUT:-$ROOT/models/slm.gguf}"
BASE_REPO="${BASE_REPO:-LiquidAI/LFM2.5-350M}"
ADAPTER_REPO="${ADAPTER_REPO:-alejandro-bustamante/LFM2.5-350M-finetuned-smart-home}"
ADAPTER_SUBDIR="${ADAPTER_SUBDIR:-best}"
LLAMA_SRC="${LLAMA_CPP_SRC:-$ROOT/.native/src/llama.cpp}"
LLAMA_REV="${LLAMA_CPP_REV:-b10330}"

for tool in uv curl python3 git; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		echo "missing required tool: $tool" >&2
		exit 1
	fi
done

if [ ! -f "$LLAMA_SRC/convert_hf_to_gguf.py" ]; then
	echo "converting llama.cpp source not found at $LLAMA_SRC" >&2
	echo "set LLAMA_CPP_SRC or run scripts/build-native.sh first" >&2
	exit 1
fi

mkdir -p "$WORK/base" "$WORK/adapter" "$(dirname "$OUT")"

if [ ! -x "$WORK/venv/bin/python" ] || [ "${RECREATE_VENV:-0}" = "1" ]; then
	rm -rf "$WORK/venv"
	uv venv --python /usr/bin/python3 --system-site-packages "$WORK/venv"
fi
uv pip install --python "$WORK/venv/bin/python" --no-deps -q \
	"transformers==5.27.1" "peft==0.22.0" "safetensors==0.8.0" \
	"sentencepiece==0.2.3" \
	"tokenizers==0.23.3" "accelerate==1.16.0"

fetch() {
	local url="$1" dest="$2"
	if [ ! -s "$dest" ]; then
		curl -sSL -o "$dest" "$url"
	fi
}

for f in config.json generation_config.json tokenizer.json tokenizer_config.json chat_template.jinja model.safetensors; do
	fetch "https://huggingface.co/$BASE_REPO/resolve/main/$f" "$WORK/base/$f" &
done
fetch "https://huggingface.co/$ADAPTER_REPO/resolve/main/$ADAPTER_SUBDIR/adapter_config.json" "$WORK/adapter/adapter_config.json" &
fetch "https://huggingface.co/$ADAPTER_REPO/resolve/main/$ADAPTER_SUBDIR/adapter_model.safetensors" "$WORK/adapter/adapter_model.safetensors" &
wait

cat > "$WORK/merge.py" <<EOF
import torch
from transformers import AutoModelForCausalLM, AutoTokenizer
from peft import PeftModel

base = "$WORK/base"
adapter = "$WORK/adapter"
out = "$WORK/merged"

tok = AutoTokenizer.from_pretrained(base)
tok.save_pretrained(out)
model = AutoModelForCausalLM.from_pretrained(base, dtype=torch.bfloat16, use_kernels=False)
model = PeftModel.from_pretrained(model, adapter)
model = model.merge_and_unload()
model.save_pretrained(out, safe_serialization=True)
print("merged saved to", out)
EOF

echo "merging LoRA adapter from $ADAPTER_REPO ($ADAPTER_SUBDIR)"
rm -rf "$WORK/merged"
"$WORK/venv/bin/python" "$WORK/merge.py"

echo "converting merged model to GGUF Q8_0"
"$WORK/venv/bin/python" "$LLAMA_SRC/convert_hf_to_gguf.py" "$WORK/merged" \
	--outfile "$WORK/slm-q8_0.gguf" --outtype q8_0

cp "$WORK/slm-q8_0.gguf" "$OUT"
echo
echo "model ready: $OUT"
sha256sum "$OUT"
echo "work directory kept at $WORK (remove it to free disk space)"
