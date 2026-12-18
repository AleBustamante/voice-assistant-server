// Package demolog defines optional local events for demo mode and a readable
// Spanish presenter. Events carry no transcript, model output, response text,
// audio, or credentials.
package demolog

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
	"github.com/AleBustamante/voice-assistant-server/internal/home"
)

// Event kinds.
const (
	KindPreload    = "preload"
	KindRegenerate = "regenerate"
	KindCommand    = "command"
	KindVoice      = "voice"
	KindInterpret  = "interpret"
	KindAction     = "action"
	KindResponse   = "response"
	KindTotal      = "total"
)

// Event is one local observation for the demo presenter.
type Event struct {
	Kind         string
	Satellite    string
	Duration     time.Duration
	Entities     int
	EntitiesList []home.Entity
	HasSpeech    bool
	Cache        string // "hit", "miss", "none", or ""
	Negative     bool
	Calls        []catalog.ToolCall
	Results      []ActionResult
	Outcome      string // "ok", "error", "negative"
}

// ActionResult is the outcome of one validated tool call.
type ActionResult struct {
	Call catalog.ToolCall
	Err  bool
}

// Observer consumes demo events. A nil observer is ignored by callers.
type Observer interface {
	Observe(Event)
}

// Presenter writes plain Spanish lines with a clear prefix.
type Presenter struct {
	out io.Writer
	mu  sync.Mutex
}

// NewPresenter creates a presenter that writes to out.
func NewPresenter(out io.Writer) *Presenter {
	return &Presenter{out: out}
}

// Observe prints one readable line for ev.
func (p *Presenter) Observe(ev Event) {
	line := formatEvent(ev)
	if line == "" {
		return
	}
	p.mu.Lock()
	fmt.Fprintln(p.out, line)
	p.mu.Unlock()
}

func formatEvent(ev Event) string {
	sat := satelliteName(ev.Satellite)
	dur := formatDuration(ev.Duration)
	switch ev.Kind {
	case KindPreload:
		return fmt.Sprintf("[demo] caché de prompt precargada para %s: %d entidades (%s)", sat, ev.Entities, dur)
	case KindRegenerate:
		return fmt.Sprintf("[demo] contexto actualizado (%d entidades); caché de prompt regenerada para %s (%s)", ev.Entities, sat, dur)
	case KindCommand:
		return fmt.Sprintf("[demo] comando recibido en %s", sat)
	case KindVoice:
		switch {
		case ev.Outcome == "error":
			return fmt.Sprintf("[demo] error al reconocer la voz (%s)", dur)
		case !ev.HasSpeech:
			return fmt.Sprintf("[demo] sin voz detectada (%s)", dur)
		default:
			return fmt.Sprintf("[demo] voz reconocida (%s)", dur)
		}
	case KindInterpret:
		cache := cacheText(ev.Cache)
		switch {
		case ev.Outcome == "error":
			return fmt.Sprintf("[demo] no se pudo interpretar el comando (%s)", withCache(cache, dur))
		case ev.Negative:
			return fmt.Sprintf("[demo] respuesta breve sin acción (%s)", withCache(cache, dur))
		default:
			actions := FormatActions(ev.Calls, ev.EntitiesList)
			if actions == "" {
				actions = "sin acción"
			}
			return fmt.Sprintf("[demo] comando interpretado: %s (%s)", actions, withCache(cache, dur))
		}
	case KindAction:
		if ev.Outcome == "error" {
			return fmt.Sprintf("[demo] no se pudo ejecutar la acción (%s)", dur)
		}
		actions := actionSummary(ev)
		if actions == "" {
			actions = "acción completada"
		}
		if hasErrors(ev.Results) {
			return fmt.Sprintf("[demo] acción ejecutada con avisos: %s (%s)", actions, dur)
		}
		return fmt.Sprintf("[demo] acción ejecutada: %s (%s)", actions, dur)
	case KindResponse:
		if ev.Outcome == "error" {
			return fmt.Sprintf("[demo] error al generar la respuesta de voz (%s)", dur)
		}
		return fmt.Sprintf("[demo] respuesta de voz generada (%s)", dur)
	case KindTotal:
		return fmt.Sprintf("[demo] comando terminado en %s", dur)
	}
	return ""
}

func satelliteName(id string) string {
	if id == "" {
		return "satélite"
	}
	return "«" + id + "»"
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

func cacheText(cache string) string {
	switch cache {
	case "hit":
		return "caché reutilizada"
	case "miss":
		return "caché regenerada"
	case "none":
		return "caché no disponible"
	}
	return ""
}

func withCache(cache, dur string) string {
	if cache == "" {
		return dur
	}
	return cache + ", " + dur
}

func hasErrors(results []ActionResult) bool {
	for _, r := range results {
		if r.Err {
			return true
		}
	}
	return false
}

func actionSummary(ev Event) string {
	if len(ev.Results) > 0 {
		names := make(map[string]string, len(ev.EntitiesList))
		for _, e := range ev.EntitiesList {
			if e.FriendlyName != "" {
				names[strings.ToLower(e.FriendlyName)] = e.FriendlyName
			}
		}
		parts := make([]string, 0, len(ev.Results))
		seen := make(map[string]bool)
		for _, r := range ev.Results {
			if r.Err {
				// Keep the device name readable without internal errors.
				label := formatAction(r.Call, names)
				if label == "" {
					label = "acción con error"
				} else {
					label += " (error)"
				}
				if !seen[label] {
					parts = append(parts, label)
					seen[label] = true
				}
				continue
			}
			label := formatAction(r.Call, names)
			if label != "" && !seen[label] {
				parts = append(parts, label)
				seen[label] = true
			}
		}
		return strings.Join(parts, "; ")
	}
	return FormatActions(ev.Calls, ev.EntitiesList)
}

// FormatActions renders validated tool calls as Spanish action summaries from
// the call arguments and known entity names. It never prints tool names or JSON.
func FormatActions(calls []catalog.ToolCall, entities []home.Entity) string {
	names := make(map[string]string, len(entities))
	for _, e := range entities {
		if e.FriendlyName != "" {
			names[strings.ToLower(e.FriendlyName)] = e.FriendlyName
		}
	}
	parts := make([]string, 0, len(calls))
	seen := make(map[string]bool)
	for _, call := range calls {
		label := formatAction(call, names)
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		parts = append(parts, label)
	}
	return strings.Join(parts, "; ")
}

func formatAction(call catalog.ToolCall, names map[string]string) string {
	target := actionTarget(call.Arguments, names)
	switch call.Name {
	case "HassTurnOn":
		return "encender " + orDefault(target, "dispositivo")
	case "HassTurnOff":
		return "apagar " + orDefault(target, "dispositivo")
	case "HassSetPosition":
		pos, ok := numberArg(call.Arguments, "position")
		switch {
		case ok && pos == 0:
			return "cerrar " + orDefault(target, "dispositivo")
		case ok && pos == 100:
			return "abrir " + orDefault(target, "dispositivo")
		case ok:
			return fmt.Sprintf("ajustar la posición de %s a %s%%", orDefault(target, "dispositivo"), formatNumber(pos))
		default:
			return "ajustar la posición de " + orDefault(target, "dispositivo")
		}
	case "HassLightSet":
		return lightAction(call.Arguments, target)
	case "HassFanSetSpeed":
		if p, ok := numberArg(call.Arguments, "percentage"); ok {
			return fmt.Sprintf("ajustar la velocidad de %s a %s%%", orDefault(target, "ventilador"), formatNumber(p))
		}
		return "ajustar la velocidad de " + orDefault(target, "ventilador")
	case "HassClimateSetTemperature":
		if t, ok := numberArg(call.Arguments, "temperature"); ok {
			return fmt.Sprintf("ajustar la temperatura de %s a %s °C", orDefault(target, "aire acondicionado"), formatNumber(t))
		}
		return "ajustar la temperatura de " + orDefault(target, "aire acondicionado")
	case "HassClimateSetFanMode":
		if mode, ok := stringArg(call.Arguments, "fan_mode"); ok {
			return fmt.Sprintf("cambiar el modo de ventilador de %s a %s", orDefault(target, "aire acondicionado"), mode)
		}
		return "cambiar el modo de ventilador de " + orDefault(target, "aire acondicionado")
	case "HassGetState":
		return "consultar el estado de " + orDefault(target, "dispositivo")
	case "HassClimateGetTemperature":
		return "consultar la temperatura de " + orDefault(target, "aire acondicionado")
	case "HassGetCurrentDate":
		return "consultar la fecha"
	case "HassGetCurrentTime":
		return "consultar la hora"
	case "HassGetWeather":
		return "consultar el clima"
	case "HassShoppingListAddItem", "HassListAddItem":
		if item, ok := stringArg(call.Arguments, "item"); ok {
			return fmt.Sprintf("añadir «%s» a %s", item, listTarget(call.Arguments, target))
		}
		return "añadir un artículo a " + listTarget(call.Arguments, target)
	case "HassShoppingListCompleteItem", "HassListCompleteItem":
		if item, ok := stringArg(call.Arguments, "item"); ok {
			return fmt.Sprintf("marcar «%s» como completado en %s", item, listTarget(call.Arguments, target))
		}
		return "marcar un artículo como completado en " + listTarget(call.Arguments, target)
	case "HassListRemoveItem":
		if item, ok := stringArg(call.Arguments, "item"); ok {
			return fmt.Sprintf("quitar «%s» de %s", item, listTarget(call.Arguments, target))
		}
		return "quitar un artículo de " + listTarget(call.Arguments, target)
	}
	return "acción sobre la casa"
}

func lightAction(args map[string]any, target string) string {
	t := orDefault(target, "luz")
	var parts []string
	if b, ok := numberArg(args, "brightness"); ok {
		parts = append(parts, fmt.Sprintf("ajustar el brillo de %s al %s%%", t, formatNumber(b)))
	}
	if c, ok := stringArg(args, "color"); ok {
		parts = append(parts, fmt.Sprintf("cambiar el color de %s a %s", t, c))
	}
	if temp, ok := numberArg(args, "temperature"); ok {
		parts = append(parts, fmt.Sprintf("cambiar la temperatura de color de %s a %s K", t, formatNumber(temp)))
	}
	if len(parts) == 0 {
		return "ajustar " + t
	}
	return strings.Join(parts, " y ")
}

func listTarget(args map[string]any, target string) string {
	if name, ok := stringArg(args, "name"); ok && name != "" {
		return name
	}
	return "la lista de la compra"
}

func actionTarget(args map[string]any, names map[string]string) string {
	if name, ok := stringArg(args, "name"); ok && strings.TrimSpace(name) != "" {
		if canonical, found := names[strings.ToLower(strings.TrimSpace(name))]; found {
			return canonical
		}
		return strings.TrimSpace(name)
	}
	domain := domainText(args)
	area, hasArea := stringArg(args, "area")
	if hasArea && area != "" {
		if domain != "" {
			return domain + " de " + area
		}
		return "los dispositivos de " + area
	}
	return domain
}

func domainText(args map[string]any) string {
	raw, ok := args["domain"]
	if !ok {
		return ""
	}
	domains := stringList(raw)
	if len(domains) == 0 {
		return ""
	}
	sort.Strings(domains)
	parts := make([]string, 0, len(domains))
	for _, d := range domains {
		switch strings.ToLower(d) {
		case "light":
			parts = append(parts, "las luces")
		case "switch", "outlet":
			parts = append(parts, "los enchufes")
		case "cover":
			parts = append(parts, "las cortinas")
		case "climate":
			parts = append(parts, "el aire acondicionado")
		case "fan":
			parts = append(parts, "los ventiladores")
		case "media_player":
			parts = append(parts, "los reproductores")
		default:
			parts = append(parts, "los dispositivos")
		}
	}
	return strings.Join(parts, " y ")
}

func stringList(v any) []string {
	switch a := v.(type) {
	case []string:
		return a
	case []any:
		out := make([]string, 0, len(a))
		for _, item := range a {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func stringArg(args map[string]any, key string) (string, bool) {
	v, ok := args[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func numberArg(args map[string]any, key string) (float64, bool) {
	v, ok := args[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case float32:
		return float64(n), true
	}
	return 0, false
}

func formatNumber(f float64) string {
	if f == float64(int64(f)) {
		return fmt.Sprintf("%d", int64(f))
	}
	return fmt.Sprintf("%.1f", f)
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
