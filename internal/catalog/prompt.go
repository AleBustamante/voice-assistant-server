package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Ordered JSON values used to flatten tools.json into the Liquid prompt
// format without changing key order or JSON spacing.
type jsonKind int

const (
	jsonNull jsonKind = iota
	jsonBool
	jsonNumber
	jsonString
	jsonArray
	jsonObject
)

type jsonValue struct {
	kind jsonKind
	b    bool
	num  string
	str  string
	arr  []jsonValue
	obj  []jsonMember
}

type jsonMember struct {
	key   string
	value jsonValue
}

func decodeOrderedJSON(data []byte) (jsonValue, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeOrderedValue(dec)
	if err != nil {
		return jsonValue{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return jsonValue{}, fmt.Errorf("unexpected trailing JSON value")
		}
		return jsonValue{}, err
	}
	return v, nil
}

func decodeOrderedValue(dec *json.Decoder) (jsonValue, error) {
	tok, err := dec.Token()
	if err != nil {
		return jsonValue{}, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '[':
			var arr []jsonValue
			for dec.More() {
				v, err := decodeOrderedValue(dec)
				if err != nil {
					return jsonValue{}, err
				}
				arr = append(arr, v)
			}
			if _, err := dec.Token(); err != nil {
				return jsonValue{}, err
			}
			return jsonValue{kind: jsonArray, arr: arr}, nil
		case '{':
			var obj []jsonMember
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return jsonValue{}, err
				}
				key, ok := keyTok.(string)
				if !ok {
					return jsonValue{}, fmt.Errorf("object key is not a string")
				}
				v, err := decodeOrderedValue(dec)
				if err != nil {
					return jsonValue{}, err
				}
				obj = append(obj, jsonMember{key: key, value: v})
			}
			if _, err := dec.Token(); err != nil {
				return jsonValue{}, err
			}
			return jsonValue{kind: jsonObject, obj: obj}, nil
		default:
			return jsonValue{}, fmt.Errorf("unexpected delimiter %q", t)
		}
	case string:
		return jsonValue{kind: jsonString, str: t}, nil
	case json.Number:
		return jsonValue{kind: jsonNumber, num: t.String()}, nil
	case bool:
		return jsonValue{kind: jsonBool, b: t}, nil
	case nil:
		return jsonValue{kind: jsonNull}, nil
	default:
		return jsonValue{}, fmt.Errorf("unexpected JSON token")
	}
}

func (v jsonValue) member(key string) (jsonValue, bool) {
	for _, m := range v.obj {
		if m.key == key {
			return m.value, true
		}
	}
	return jsonValue{}, false
}

// flattenToolsPrompt renders the flat Liquid tool list for the model prompt:
// [{"name": ..., "description": ..., "parameters": ...}, ...] with Python
// json.dumps separators and UTF-8 text.
func flattenToolsPrompt(data []byte) (string, error) {
	root, err := decodeOrderedJSON(data)
	if err != nil {
		return "", fmt.Errorf("parse tool catalog for prompt: %w", err)
	}
	if root.kind != jsonArray || len(root.arr) == 0 {
		return "", fmt.Errorf("parse tool catalog for prompt: want a non-empty array")
	}
	flat := make([]jsonValue, 0, len(root.arr))
	for i, item := range root.arr {
		if item.kind != jsonObject {
			return "", fmt.Errorf("parse tool catalog for prompt: tool %d is not an object", i)
		}
		fn := item
		if inner, ok := item.member("function"); ok {
			if inner.kind != jsonObject {
				return "", fmt.Errorf("parse tool catalog for prompt: tool %d function is not an object", i)
			}
			fn = inner
		}
		name, ok := fn.member("name")
		if !ok || name.kind != jsonString || name.str == "" {
			return "", fmt.Errorf("parse tool catalog for prompt: tool %d has no name", i)
		}
		description, ok := fn.member("description")
		if !ok {
			description = jsonValue{kind: jsonString}
		}
		if description.kind != jsonString {
			return "", fmt.Errorf("parse tool catalog for prompt: tool %d description is not a string", i)
		}
		parameters, ok := fn.member("parameters")
		if !ok {
			parameters = jsonValue{
				kind: jsonObject,
				obj: []jsonMember{
					{key: "type", value: jsonValue{kind: jsonString, str: "object"}},
					{key: "properties", value: jsonValue{kind: jsonObject}},
				},
			}
		}
		flat = append(flat, jsonValue{
			kind: jsonObject,
			obj: []jsonMember{
				{key: "name", value: name},
				{key: "description", value: description},
				{key: "parameters", value: parameters},
			},
		})
	}
	var b strings.Builder
	renderJSONValue(&b, jsonValue{kind: jsonArray, arr: flat})
	return b.String(), nil
}

func renderJSONValue(b *strings.Builder, v jsonValue) {
	switch v.kind {
	case jsonNull:
		b.WriteString("null")
	case jsonBool:
		if v.b {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case jsonNumber:
		b.WriteString(v.num)
	case jsonString:
		writeJSONString(b, v.str)
	case jsonArray:
		b.WriteByte('[')
		for i, item := range v.arr {
			if i > 0 {
				b.WriteString(", ")
			}
			renderJSONValue(b, item)
		}
		b.WriteByte(']')
	case jsonObject:
		b.WriteByte('{')
		for i, m := range v.obj {
			if i > 0 {
				b.WriteString(", ")
			}
			writeJSONString(b, m.key)
			b.WriteString(": ")
			renderJSONValue(b, m.value)
		}
		b.WriteByte('}')
	}
}

// writeJSONString writes a JSON string like Python json.dumps with
// ensure_ascii=False: it escapes quotes, backslashes and control characters,
// and leaves non-ASCII text as UTF-8.
func writeJSONString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u`)
				b.WriteString(pad4(strconv.FormatInt(int64(r), 16)))
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

func pad4(s string) string {
	for len(s) < 4 {
		s = "0" + s
	}
	return s
}
