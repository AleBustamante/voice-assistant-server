// Package catalog loads the fixed tool catalog used to train the SLM and
// validates tool calls against it before they reach Home Assistant.
package catalog

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ExpectedSHA256 is the SHA-256 of the exact tools.json copied from the
// dataset repository. A mismatch means the catalog is not the one used to
// train the model.
const ExpectedSHA256 = "be171d9b1ea6451969d9191c39ce449b1f1ff5b61210b566c0993040627a4e22"

//go:embed tools.json
var toolsJSON []byte

// Property is one argument slot of a tool, normalized from the JSON schema.
type Property struct {
	Name        string
	Type        string
	ItemType    string
	Enum        []string
	ItemEnum    []string
	Minimum     *float64
	Maximum     *float64
	Description string
}

// Tool is one function entry of the catalog.
type Tool struct {
	Name        string
	Description string
	Properties  []Property
	Required    []string
}

// Property returns the slot with the given name.
func (t Tool) Property(name string) (Property, bool) {
	for _, p := range t.Properties {
		if p.Name == name {
			return p, true
		}
	}
	return Property{}, false
}

// HasRequired reports whether the slot is required by the tool.
func (t Tool) HasRequired(name string) bool {
	for _, r := range t.Required {
		if r == name {
			return true
		}
	}
	return false
}

// Catalog is the immutable set of tools loaded from tools.json.
type Catalog struct {
	tools     []Tool
	byName    map[string]int
	raw       []byte
	hash      string
	flatTools string
}

// ToolCall is a structured invocation of one catalog tool.
type ToolCall struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments"`
}

// Load parses the embedded tools.json.
func Load() (*Catalog, error) {
	return Parse(toolsJSON)
}

// Parse parses a tools.json payload in OpenAI function format.
func Parse(data []byte) (*Catalog, error) {
	var raw []rawTool
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse tool catalog: %w", err)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("parse tool catalog: empty list")
	}

	flatTools, err := flattenToolsPrompt(data)
	if err != nil {
		return nil, err
	}
	c := &Catalog{
		tools:     make([]Tool, 0, len(raw)),
		byName:    make(map[string]int, len(raw)),
		raw:       append([]byte(nil), data...),
		flatTools: flatTools,
	}
	sum := sha256.Sum256(data)
	c.hash = hex.EncodeToString(sum[:])

	for i, rt := range raw {
		if rt.Type != "function" {
			return nil, fmt.Errorf("parse tool catalog: tool %d has type %q, want function", i, rt.Type)
		}
		fn := rt.Function
		if fn.Name == "" {
			return nil, fmt.Errorf("parse tool catalog: tool %d has empty name", i)
		}
		if _, dup := c.byName[fn.Name]; dup {
			return nil, fmt.Errorf("parse tool catalog: duplicate tool %q", fn.Name)
		}

		props := make([]Property, 0, len(fn.Parameters.Properties))
		for slot, p := range fn.Parameters.Properties {
			props = append(props, p.normalize(slot))
		}
		sort.Slice(props, func(i, j int) bool { return props[i].Name < props[j].Name })

		required := append([]string(nil), fn.Parameters.Required...)
		for _, r := range required {
			if _, ok := findProperty(props, r); !ok {
				return nil, fmt.Errorf("parse tool catalog: %s requires unknown slot %q", fn.Name, r)
			}
		}

		c.byName[fn.Name] = len(c.tools)
		c.tools = append(c.tools, Tool{
			Name:        fn.Name,
			Description: fn.Description,
			Properties:  props,
			Required:    required,
		})
	}
	return c, nil
}

// Tools returns the tools in the stable order of tools.json.
func (c *Catalog) Tools() []Tool {
	return append([]Tool(nil), c.tools...)
}

// Lookup returns the tool with the given name.
func (c *Catalog) Lookup(name string) (Tool, bool) {
	i, ok := c.byName[name]
	if !ok {
		return Tool{}, false
	}
	return c.tools[i], true
}

// Hash returns the lowercase hexadecimal SHA-256 of the raw catalog file.
func (c *Catalog) Hash() string {
	return c.hash
}

// Raw returns a copy of the raw tools.json content, in the format the model
// prompt expects.
func (c *Catalog) Raw() []byte {
	return append([]byte(nil), c.raw...)
}

// FlatToolsJSON returns the flattened Liquid tool list rendered with
// Python-compatible JSON formatting, for the model prompt's "List of tools".
func (c *Catalog) FlatToolsJSON() string {
	return c.flatTools
}

func findProperty(props []Property, name string) (Property, bool) {
	for _, p := range props {
		if p.Name == name {
			return p, true
		}
	}
	return Property{}, false
}

type rawTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Parameters  rawParameters `json:"parameters"`
	} `json:"function"`
}

type rawParameters struct {
	Type       string                 `json:"type"`
	Properties map[string]rawProperty `json:"properties"`
	Required   []string               `json:"required"`
}

type rawProperty struct {
	Type        string        `json:"type"`
	Description string        `json:"description"`
	Enum        []string      `json:"enum"`
	Items       *rawProperty  `json:"items"`
	Minimum     *float64      `json:"minimum"`
	Maximum     *float64      `json:"maximum"`
	AllOf       []rawProperty `json:"allOf"`
}

func (p rawProperty) normalize(name string) Property {
	out := Property{
		Name:        name,
		Type:        p.Type,
		Enum:        p.Enum,
		Minimum:     p.Minimum,
		Maximum:     p.Maximum,
		Description: p.Description,
	}
	if p.Items != nil {
		out.ItemType = p.Items.Type
		out.ItemEnum = p.Items.Enum
	}
	for _, sub := range p.AllOf {
		if out.Type == "" {
			out.Type = sub.Type
		}
		if out.Minimum == nil {
			out.Minimum = sub.Minimum
		}
		if out.Maximum == nil {
			out.Maximum = sub.Maximum
		}
		if out.Description == "" {
			out.Description = sub.Description
		}
	}
	return out
}

// JSONMessage is used by tests and docs to keep the raw format check simple.
func (c *Catalog) ToolNames() string {
	names := make([]string, 0, len(c.tools))
	for _, t := range c.tools {
		names = append(names, t.Name)
	}
	return strings.Join(names, ",")
}
