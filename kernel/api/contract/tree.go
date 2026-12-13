package contract

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"

	"gopkg.in/yaml.v3"
)

// node is a JSON object as read from the document.
type node = map[string]any

// ErrShape means the document is not a tree of objects, lists and scalars with text keys.
var ErrShape = errors.New("contract: the document is not a tree of objects with text keys")

// readTree decodes YAML into a tree of node, []any, string, bool, float64 and nil.
func readTree(data []byte) (node, error) {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("contract: not YAML: %w", err)
	}
	v, err := normalise(raw)
	if err != nil {
		return nil, err
	}
	root, ok := v.(node)
	if !ok {
		return nil, fmt.Errorf("%w: the top is not an object", ErrShape)
	}
	return root, nil
}

func normalise(v any) (any, error) {
	switch t := v.(type) {
	case map[string]any:
		out := make(node, len(t))
		for k, e := range t {
			n, err := normalise(e)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
		return out, nil
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			n, err := normalise(e)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
		return out, nil
	case int:
		return float64(t), nil
	case int64:
		return float64(t), nil
	case uint64:
		return float64(t), nil
	case string, bool, float64, nil:
		return t, nil
	}
	return nil, fmt.Errorf("%w: a value of kind %T", ErrShape, v)
}

func getNode(n node, key string) node {
	m, ok := n[key].(map[string]any)
	if !ok {
		return nil
	}
	return m
}

func getList(n node, key string) []any {
	l, ok := n[key].([]any)
	if !ok {
		return nil
	}
	return l
}

func getString(n node, key string) string {
	s, ok := n[key].(string)
	if !ok {
		return ""
	}
	return s
}

func getBool(n node, key string) bool {
	b, ok := n[key].(bool)
	return ok && b
}

func getNumber(n node, key string) (float64, bool) {
	f, ok := n[key].(float64)
	return f, ok
}

func getStrings(n node, key string) []string {
	var out []string
	for _, e := range getList(n, key) {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func sortedKeys(n node) []string {
	keys := make([]string, 0, len(n))
	for k := range n {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// keyOrder is the order a reader expects keys in; any other key follows, alphabetically.
func keyOrder(k string) int {
	order := []string{"openapi", "info", "servers", "tags", "paths", "components", "operationId", "summary", "description", "tags", "parameters", "requestBody", "responses", "name", "in", "required", "schema", "type", "title"}
	for i, o := range order {
		if o == k {
			return i
		}
	}
	return len(order)
}

// toYAMLNode builds a YAML node with a stable, readable key order, so the same tree is always written as the same bytes.
func toYAMLNode(v any) *yaml.Node {
	switch t := v.(type) {
	case node:
		keys := sortedKeys(t)
		sort.SliceStable(keys, func(i, j int) bool { return keyOrder(keys[i]) < keyOrder(keys[j]) })
		out := &yaml.Node{Kind: yaml.MappingNode}
		for _, k := range keys {
			out.Content = append(out.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, toYAMLNode(t[k]))
		}
		return out
	case []any:
		out := &yaml.Node{Kind: yaml.SequenceNode}
		for _, e := range t {
			out.Content = append(out.Content, toYAMLNode(e))
		}
		return out
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: t}
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(t)}
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(t), 10)}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(t, 'g', -1, 64)}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}
