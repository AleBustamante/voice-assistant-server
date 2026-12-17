package interpretation

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/AleBustamante/voice-assistant-server/internal/catalog"
)

// ParseKind is the kind of model completion.
type ParseKind int

const (
	// ParseText is a negative request with a plain Spanish response.
	ParseText ParseKind = iota
	// ParseToolCalls is one or more tool calls.
	ParseToolCalls
)

// ParseResult is the parsed completion.
type ParseResult struct {
	Kind  ParseKind
	Text  string
	Calls []catalog.ToolCall
}

// ParseCompletion parses an LFM2.5 completion into tool calls or negative text.
// Malformed output returns an error without including the raw completion.
func ParseCompletion(raw string) (ParseResult, error) {
	t := strings.ReplaceAll(raw, imEnd, "")
	t = strings.ReplaceAll(t, endOfText, "")
	t = strings.TrimSpace(t)
	if t == "" {
		return ParseResult{}, fmt.Errorf("empty completion")
	}

	if !strings.Contains(t, toolCallStart) {
		if strings.Contains(t, toolCallEnd) {
			return ParseResult{}, fmt.Errorf("malformed completion: tool call end without start")
		}
		return ParseResult{Kind: ParseText, Text: t}, nil
	}

	if !strings.HasPrefix(t, toolCallStart) {
		return ParseResult{}, fmt.Errorf("malformed completion: text before tool call")
	}
	rest := t[len(toolCallStart):]
	endIdx := strings.Index(rest, toolCallEnd)
	if endIdx < 0 {
		return ParseResult{}, fmt.Errorf("malformed completion: missing tool call end")
	}
	inner := strings.TrimSpace(rest[:endIdx])
	trailing := strings.TrimSpace(rest[endIdx+len(toolCallEnd):])
	if trailing != "" {
		return ParseResult{}, fmt.Errorf("malformed completion: trailing text after tool call")
	}

	p := &literalParser{s: inner}
	calls, err := p.parseCalls()
	if err != nil {
		return ParseResult{}, fmt.Errorf("malformed completion: %w", err)
	}
	if len(calls) == 0 {
		return ParseResult{}, fmt.Errorf("malformed completion: empty tool call list")
	}
	return ParseResult{Kind: ParseToolCalls, Calls: calls}, nil
}

type literalParser struct {
	s   string
	pos int
}

func (p *literalParser) skipSpace() {
	for p.pos < len(p.s) {
		r, size := utf8.DecodeRuneInString(p.s[p.pos:])
		if !unicode.IsSpace(r) {
			return
		}
		p.pos += size
	}
}

func (p *literalParser) eof() bool {
	p.skipSpace()
	return p.pos >= len(p.s)
}

func (p *literalParser) expect(ch byte) error {
	p.skipSpace()
	if p.pos >= len(p.s) || p.s[p.pos] != ch {
		return fmt.Errorf("expected %q", ch)
	}
	p.pos++
	return nil
}

func (p *literalParser) parseCalls() ([]catalog.ToolCall, error) {
	if err := p.expect('['); err != nil {
		return nil, err
	}
	var calls []catalog.ToolCall
	p.skipSpace()
	if p.pos < len(p.s) && p.s[p.pos] == ']' {
		p.pos++
		if !p.eof() {
			return nil, fmt.Errorf("unexpected trailing input")
		}
		return calls, nil
	}
	for {
		call, err := p.parseCall()
		if err != nil {
			return nil, err
		}
		calls = append(calls, call)
		p.skipSpace()
		if p.pos >= len(p.s) {
			return nil, fmt.Errorf("unterminated call list")
		}
		switch p.s[p.pos] {
		case ',':
			p.pos++
			continue
		case ']':
			p.pos++
			if !p.eof() {
				return nil, fmt.Errorf("unexpected trailing input")
			}
			return calls, nil
		default:
			return nil, fmt.Errorf("expected ',' or ']'")
		}
	}
}

func (p *literalParser) parseCall() (catalog.ToolCall, error) {
	name, err := p.parseIdentifier()
	if err != nil {
		return catalog.ToolCall{}, err
	}
	if err := p.expect('('); err != nil {
		return catalog.ToolCall{}, err
	}
	args := make(map[string]any)
	p.skipSpace()
	if p.pos < len(p.s) && p.s[p.pos] == ')' {
		p.pos++
		return catalog.ToolCall{Name: name, Arguments: args}, nil
	}
	for {
		key, err := p.parseIdentifier()
		if err != nil {
			return catalog.ToolCall{}, err
		}
		if err := p.expect('='); err != nil {
			return catalog.ToolCall{}, err
		}
		val, err := p.parseValue()
		if err != nil {
			return catalog.ToolCall{}, err
		}
		if _, dup := args[key]; dup {
			return catalog.ToolCall{}, fmt.Errorf("duplicate argument %q", key)
		}
		args[key] = val
		p.skipSpace()
		if p.pos >= len(p.s) {
			return catalog.ToolCall{}, fmt.Errorf("unterminated call")
		}
		switch p.s[p.pos] {
		case ',':
			p.pos++
			continue
		case ')':
			p.pos++
			return catalog.ToolCall{Name: name, Arguments: args}, nil
		default:
			return catalog.ToolCall{}, fmt.Errorf("expected ',' or ')'")
		}
	}
}

func (p *literalParser) parseIdentifier() (string, error) {
	p.skipSpace()
	start := p.pos
	if p.pos >= len(p.s) {
		return "", fmt.Errorf("expected identifier")
	}
	r, size := utf8.DecodeRuneInString(p.s[p.pos:])
	if r != '_' && !unicode.IsLetter(r) {
		return "", fmt.Errorf("expected identifier")
	}
	p.pos += size
	for p.pos < len(p.s) {
		r, size = utf8.DecodeRuneInString(p.s[p.pos:])
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			break
		}
		p.pos += size
	}
	return p.s[start:p.pos], nil
}

func (p *literalParser) parseValue() (any, error) {
	p.skipSpace()
	if p.pos >= len(p.s) {
		return nil, fmt.Errorf("expected value")
	}
	switch c := p.s[p.pos]; {
	case c == '"' || c == '\'':
		return p.parseString()
	case c == '[':
		return p.parseList()
	case c == '{':
		return p.parseDict()
	case c == '+' || c == '-' || (c >= '0' && c <= '9'):
		return p.parseNumber()
	case strings.HasPrefix(p.s[p.pos:], "True"):
		p.pos += len("True")
		return true, nil
	case strings.HasPrefix(p.s[p.pos:], "False"):
		p.pos += len("False")
		return false, nil
	case strings.HasPrefix(p.s[p.pos:], "None"):
		p.pos += len("None")
		return nil, nil
	default:
		return nil, fmt.Errorf("unsupported literal")
	}
}

func (p *literalParser) parseString() (string, error) {
	quote := p.s[p.pos]
	p.pos++
	var b strings.Builder
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		if c == quote {
			p.pos++
			return b.String(), nil
		}
		if c == '\\' {
			p.pos++
			if p.pos >= len(p.s) {
				return "", fmt.Errorf("unterminated escape")
			}
			esc := p.s[p.pos]
			p.pos++
			switch esc {
			case '\\', '\'', '"', '/':
				b.WriteByte(esc)
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'u':
				r, err := p.parseUnicodeEscape()
				if err != nil {
					return "", err
				}
				b.WriteRune(r)
			default:
				return "", fmt.Errorf("unsupported escape")
			}
			continue
		}
		if c == '\n' || c == '\r' {
			return "", fmt.Errorf("unterminated string")
		}
		r, size := utf8.DecodeRuneInString(p.s[p.pos:])
		b.WriteRune(r)
		p.pos += size
	}
	return "", fmt.Errorf("unterminated string")
}

func (p *literalParser) parseUnicodeEscape() (rune, error) {
	if p.pos+4 > len(p.s) {
		return 0, fmt.Errorf("short unicode escape")
	}
	v, err := strconv.ParseUint(p.s[p.pos:p.pos+4], 16, 16)
	if err != nil {
		return 0, fmt.Errorf("bad unicode escape")
	}
	p.pos += 4
	r := rune(v)
	if utf16.IsSurrogate(r) {
		if p.pos+6 <= len(p.s) && p.s[p.pos] == '\\' && p.s[p.pos+1] == 'u' {
			v2, err := strconv.ParseUint(p.s[p.pos+2:p.pos+6], 16, 16)
			if err == nil {
				r2 := utf16.DecodeRune(r, rune(v2))
				if r2 != utf8.RuneError {
					p.pos += 6
					return r2, nil
				}
			}
		}
		return utf8.RuneError, nil
	}
	return r, nil
}

func (p *literalParser) parseList() ([]any, error) {
	if err := p.expect('['); err != nil {
		return nil, err
	}
	out := make([]any, 0)
	p.skipSpace()
	if p.pos < len(p.s) && p.s[p.pos] == ']' {
		p.pos++
		return out, nil
	}
	for {
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		p.skipSpace()
		if p.pos >= len(p.s) {
			return nil, fmt.Errorf("unterminated list")
		}
		switch p.s[p.pos] {
		case ',':
			p.pos++
			continue
		case ']':
			p.pos++
			return out, nil
		default:
			return nil, fmt.Errorf("expected ',' or ']'")
		}
	}
}

func (p *literalParser) parseDict() (map[string]any, error) {
	if err := p.expect('{'); err != nil {
		return nil, err
	}
	out := make(map[string]any)
	p.skipSpace()
	if p.pos < len(p.s) && p.s[p.pos] == '}' {
		p.pos++
		return out, nil
	}
	for {
		p.skipSpace()
		if p.pos >= len(p.s) || (p.s[p.pos] != '"' && p.s[p.pos] != '\'') {
			return nil, fmt.Errorf("expected string key")
		}
		key, err := p.parseString()
		if err != nil {
			return nil, err
		}
		if err := p.expect(':'); err != nil {
			return nil, err
		}
		val, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("duplicate key")
		}
		out[key] = val
		p.skipSpace()
		if p.pos >= len(p.s) {
			return nil, fmt.Errorf("unterminated object")
		}
		switch p.s[p.pos] {
		case ',':
			p.pos++
			continue
		case '}':
			p.pos++
			return out, nil
		default:
			return nil, fmt.Errorf("expected ',' or '}'")
		}
	}
}

func (p *literalParser) parseNumber() (any, error) {
	start := p.pos
	if p.s[p.pos] == '+' || p.s[p.pos] == '-' {
		p.pos++
	}
	digits := 0
	for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
		p.pos++
		digits++
	}
	if digits == 0 {
		return nil, fmt.Errorf("bad number")
	}
	isFloat := false
	if p.pos < len(p.s) && p.s[p.pos] == '.' {
		isFloat = true
		p.pos++
		frac := 0
		for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
			p.pos++
			frac++
		}
		if frac == 0 {
			return nil, fmt.Errorf("bad number")
		}
	}
	if p.pos < len(p.s) && (p.s[p.pos] == 'e' || p.s[p.pos] == 'E') {
		isFloat = true
		p.pos++
		if p.pos < len(p.s) && (p.s[p.pos] == '+' || p.s[p.pos] == '-') {
			p.pos++
		}
		exp := 0
		for p.pos < len(p.s) && p.s[p.pos] >= '0' && p.s[p.pos] <= '9' {
			p.pos++
			exp++
		}
		if exp == 0 {
			return nil, fmt.Errorf("bad number")
		}
	}
	text := p.s[start:p.pos]
	if !isFloat {
		n, err := strconv.Atoi(text)
		if err != nil {
			return nil, fmt.Errorf("bad integer")
		}
		return n, nil
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, fmt.Errorf("bad float")
	}
	return f, nil
}
