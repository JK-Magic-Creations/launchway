package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// maxJSONDepth bounds how deeply a body may nest, so a body of brackets cannot exhaust the stack.
const maxJSONDepth = 64

// errJSON means a body is not the JSON the contract allows. It carries no part of the body.
var errJSON = errors.New("api: the body is not valid JSON")

type jsonParser struct {
	dec   *json.Decoder
	depth int
}

// parseJSON reads a body into the generic form Document.Validate takes, and refuses what encoding/json would let through:
// text that is not UTF-8, a name used twice in one object (which readers disagree about), more than one value, and a nesting
// deeper than maxJSONDepth.
func parseJSON(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%w: not UTF-8", errJSON)
	}
	p := &jsonParser{dec: json.NewDecoder(bytes.NewReader(data))}
	p.dec.UseNumber()
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	if _, terr := p.dec.Token(); !errors.Is(terr, io.EOF) {
		return nil, fmt.Errorf("%w: more than one value", errJSON)
	}
	return v, nil
}

func (p *jsonParser) value() (any, error) {
	tok, err := p.dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errJSON, err)
	}
	delim, isDelim := tok.(json.Delim)
	if !isDelim {
		return tok, nil
	}
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxJSONDepth {
		return nil, fmt.Errorf("%w: nested too deeply", errJSON)
	}
	if delim == '{' {
		return p.object()
	}
	return p.array()
}

func (p *jsonParser) object() (any, error) {
	out := map[string]any{}
	for p.dec.More() {
		keyTok, err := p.dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errJSON, err)
		}
		key, isKey := keyTok.(string)
		if !isKey {
			return nil, fmt.Errorf("%w: a name is not text", errJSON)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("%w: a name is used twice", errJSON)
		}
		v, verr := p.value()
		if verr != nil {
			return nil, verr
		}
		out[key] = v
	}
	if _, err := p.dec.Token(); err != nil {
		return nil, fmt.Errorf("%w: %w", errJSON, err)
	}
	return out, nil
}

func (p *jsonParser) array() (any, error) {
	out := []any{}
	for p.dec.More() {
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if _, err := p.dec.Token(); err != nil {
		return nil, fmt.Errorf("%w: %w", errJSON, err)
	}
	return out, nil
}

// decodeStrict reads a body into a Go value, refusing a field the type does not have and anything after the value.
func decodeStrict[T any](data []byte, into *T) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("%w: %w", errJSON, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: more than one value", errJSON)
	}
	return nil
}

// isJSONMedia says whether a Content-Type header names application/json, with at most a charset of utf-8.
func isJSONMedia(header string) bool {
	media, params, _ := strings.Cut(header, ";")
	if !strings.EqualFold(strings.TrimSpace(media), "application/json") {
		return false
	}
	params = strings.TrimSpace(params)
	return params == "" || strings.EqualFold(strings.ReplaceAll(params, " ", ""), "charset=utf-8")
}
