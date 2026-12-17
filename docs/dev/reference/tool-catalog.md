# Tool catalog

The server validates every model tool call against the fixed tool catalog in `internal/catalog/tools.json`. The file is a byte-for-byte copy of `data/tools/tools.json` from the dataset generation repository, the same file used to generate and verify the training dataset. It is embedded in the binary with `go:embed`; the `go:embed` ban applies only to model weights in `models/`.

- Tools: 25
- Format: OpenAI function list (`type`, `function.name`, `function.description`, `function.parameters`)
- SHA-256: `be171d9b1ea6451969d9191c39ce449b1f1ff5b61210b566c0993040627a4e22`
- Expected hash constant: `catalog.ExpectedSHA256`

The loader keeps the order of the file so the model prompt receives the same tool list as in training. The raw bytes are available with `Catalog.Raw`. `Catalog.FlatToolsJSON` renders the flat Liquid tool list used by the prompt (see `docs/dev/explanation/interpretation.md`).

## Tool names

`HassTurnOn`, `HassTurnOff`, `HassGetState`, `HassSetPosition`, `HassLightSet`, `HassFanSetSpeed`, `HassClimateSetTemperature`, `HassClimateGetTemperature`, `HassClimateSetFanMode`, `HassGetCurrentDate`, `HassGetCurrentTime`, `HassGetWeather`, `HassStartTimer`, `HassCancelTimer`, `HassCancelAllTimers`, `HassIncreaseTimer`, `HassDecreaseTimer`, `HassPauseTimer`, `HassUnpauseTimer`, `HassTimerStatus`, `HassShoppingListAddItem`, `HassShoppingListCompleteItem`, `HassListAddItem`, `HassListCompleteItem`, `HassListRemoveItem`.

The tool names are Home Assistant intent names. The adapter maps a validated tool call to an intent request without renaming it.

## Validation rules

`Catalog.Validate` accepts a tool call only when all checks pass:

- The tool name exists in the catalog.
- Every argument is a declared slot of that tool.
- Every required slot is present.
- Slot types match the schema: strings, arrays of strings, integers, and numbers.
- Arrays are not empty and match the item type and enum, if declared.
- String and array enums declared in the schema hold.
- Ranges hold: `brightness`, `position`, and `percentage` are 0 to 100; `HassLightSet.temperature` is 1000 to 10000; `HassClimateSetTemperature.temperature` is 16 to 30.
- `HassLightSet.color` is one of `red`, `green`, `blue`, `yellow`, `orange`, `purple`, `pink`, `white`, `skyblue`, `turquoise`, `magenta`, `cyan`.
- `HassGetState.state` is one of `on`, `off`, `open`, `closed`.
- `HassLightSet` has at least one of `brightness`, `color`, or `temperature`.
- `HassStartTimer`, `HassIncreaseTimer`, and `HassDecreaseTimer` have at least one positive value in `hours`, `minutes`, or `seconds`.
- Timer duration slots are not negative.

No tool call reaches Home Assistant before `Validate` returns no error.
