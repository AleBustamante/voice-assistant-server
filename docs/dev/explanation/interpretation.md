# Command flow and interpretation

The command orchestrator (`internal/orchestrator`) runs the stages of one voice command in order. The interpretation service (`internal/interpretation`) builds the model prompt, parses the completion, and validates tool calls. The SLM runtime (`internal/slm`) and the voice service (`internal/voice` with the `internal/sherpa` adapter) are adapters behind their interfaces.

## Stage order

1. The gateway passes the command PCM audio and satellite area to the orchestrator.
2. The voice service runs VAD (Silero) and STT (Moonshine base Spanish by default). No detected speech produces the spoken response "No escuché ningún comando." and stops the flow.
3. The orchestrator takes the latest home snapshot and calls the interpretation service with the satellite ID, the transcript, the satellite area, and the snapshot entities.
4. The interpretation service renders the prompt, calls the SLM runtime, parses the completion, and validates every tool call against the tool catalog. A negative request returns plain Spanish text. A malformed completion, invalid tool call, or timer call returns a short Spanish error response and no call reaches Home Assistant.
5. For validated calls, the orchestrator calls the home service. Result speech from successful calls is joined; if it is empty, the fallback is "Hecho.". A failed batch produces "No pude completar la acción.".
6. The voice service synthesizes the response text with Piper TTS into 16 kHz 16-bit mono PCM, and the gateway returns the audio.

Each stage failure is logged locally with the satellite ID and the stage error. Logs never contain audio, transcripts, model output, or credentials.

## Prompt contract

The contract is the same one used in the fine-tune (`code/lfm_format.py` and the official LFM2.5 chat template). `internal/interpretation` renders plain text and llama.cpp tokenizes it with the model tokenizer.

- Tools are flattened from the OpenAI wrapper in `tools.json` to `{"name", "description", "parameters"}`, keeping file order and key order. `Catalog.FlatToolsJSON` renders the list with Python-compatible JSON separators (`, ` and `: `) and UTF-8 text without HTML escaping.
- The system message starts with the exact training developer text:

```text
You are a model that can do function calling with the following functions
Eres el intérprete de comandos de voz de una casa inteligente. Responde con llamadas a herramientas para controlar la casa. Si el pedido es ambiguo, no se puede cumplir con las herramientas o el dispositivo no existe, responde con una frase breve en español.
Estás en el área «{current_area}»; los comandos genéricos («enciende las luces») deben dirigirse a esta área.
Static Context: An overview of the areas and the devices in this smart home:
- names: {friendly_name}
  domain: {domain}
  areas: {area}
```

- Entities without an area omit the `areas:` line. Entities are sorted by friendly name and then by entity ID so the prompt is deterministic. All exposed entities appear, including distractors and security entities.
- The official template appends `List of tools: [` + flattened tools joined by `, ` + `]`.
- The full prompt is:

```text
<|startoftext|><|im_start|>system\n{system content and tool list}<|im_end|>\n<|im_start|>user\n{transcript}<|im_end|>\n<|im_start|>assistant\n
```

- The expected completion is either a tool-call list or plain Spanish text, ending with `<|im_end|>`:

```text
<|tool_call_start|>[HassTurnOff(area="Sala", domain=["light"])]<|tool_call_end|><|im_end|>
```

```text
No encuentro «horno» en tu casa.<|im_end|>
```

- Generation is greedy, stops at `<|im_end|>` or another end-of-generation token, and is limited to `inference.max_new_tokens` tokens. The prompt includes `<|startoftext|>`; tokenization enables special tokens and adds no extra BOS token.

## Completion parser

`ParseCompletion` removes `<|im_end|>` and `<|endoftext|>`. Text without a tool-call block is a negative request and is returned as-is. A tool-call block must start with `<|tool_call_start|>`, contain a Python-style list of `Name(key=value, ...)` calls, and end with `<|tool_call_end|>` with no trailing text. The literal parser accepts strings with single or double quotes and escapes, integers, floats, `True`, `False`, `None`, lists, and objects. Malformed output produces an error without including the raw completion.

## Validation and timers

Every parsed call passes `Catalog.Validate`. Timer tool calls are rejected in the interpretation service until timer handling exists. Calls to security and access devices are not in the catalog, so they remain negative requests.

## Model loading and prompt cache

The SLM adapter verifies the GGUF SHA-256, loads the model once, and serves all generation calls through one owner goroutine.

`BuildPromptParts` splits the prompt into a repeated prefix and a per-command suffix. The prefix is the system turn plus the opening of the user turn; it holds the satellite area, the sorted home entities, and the flattened tool catalog. The suffix is the transcript plus the assistant turn opening. `BuildPrompt` returns `prefix + suffix` and keeps the exact prompt contract.

Each satellite has its own cached prefix because the area is part of the system prompt. The cache key is the satellite ID. The interpretation service tracks the SHA-256 digest of the rendered prefix per satellite:

- At startup, `cmd/server` takes the first home snapshot and calls `Prepare` for every configured satellite before the gateway accepts connections. A failed snapshot or preload stops startup.
- `Prepare` calls `PreparePrompt` on the SLM runtime only when the prefix digest changed. The llama.cpp adapter tokenizes and decodes the prefix once, saves the sequence state with `llama_state_seq_get_data`, and keeps it in memory.
- `Interpret` calls `GenerateCached` when the runtime supports `slm.PromptCache`. The adapter clears the context, restores the saved state with `llama_state_seq_set_data`, decodes the suffix, and samples the completion. If the digest differs from the cached one, the service prepares the prefix first, so stale context is never used.
- Runtimes that do not implement `slm.PromptCache` fall back to the full-prompt `Generate` call.
- When the home snapshot content changes (periodic refresh or `SIGHUP`), `cmd/server` calls `Prepare` for all satellites again. Unchanged prefixes are not reprocessed; changed ones replace the saved state.
- `PreparePrompt` rejects a prefix whose tokens plus `inference.max_new_tokens` exceed `inference.context_size`. The sequence state stays in memory and grows with the number of configured satellites; only one satellite is expected on the 4 GB target.
