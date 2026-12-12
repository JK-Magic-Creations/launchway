package expression

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// Functions on data: JSON, a lookup by path into nested data, hashing of text and URL-safe base64.
// The cel-go JSON and YAML functions are not enabled: the product has exactly one JSON implementation,
// this one, which fails loudly, writes keys in sorted order and has limits on size and depth.
// dataDocs documents one group of functions.
func dataDocs() []FuncDoc {
	return []FuncDoc{
		doc("json.parse", "json", "Reads JSON text into values: maps, lists, text, numbers, true/false and null. A number written without a point or exponent is a whole number and must fit in 64 bits (a larger one is an error, never a rounded decimal); one written with a point or exponent is a decimal number, so 1.0 stays a decimal. An object that has the same key twice is an error, because readers disagree about which one wins. Anything that is not JSON is an error, as is text longer than the limit (and never more than 512 KiB) or nested deeper than 64 levels.",
			ex("json.parse('{\"a\": [1, 2.5, null]}') == {'a': [1, 2.5, null]}", "true"), ex("json.parse('\"x\"')", "'x'"), ex("type(json.parse('1.0')) == double", "true"), ex("type(json.parse('10')) == int", "true"),
			bad("json.parse('{oops')", "not valid JSON"), bad("json.parse('1 2')", "more than one"), bad("json.parse('{\"a\": 1, \"a\": 2}')", "written twice"), bad("json.parse('9223372036854775808')", "64 bits")),
		doc("json.encode", "json", "Writes a value as compact JSON text with the keys in sorted order, so the same value always gives the same text. The text is also valid YAML (YAML contains JSON), so this is how to write YAML safely: build the value as a map and encode it, and never splice text into YAML by hand.",
			ex("json.encode({'b': [1, 'x'], 'a': null})", "'{\"a\":null,\"b\":[1,\"x\"]}'"), ex("json.encode(1.5)", "'1.5'"), ex("json.encode('a: b')", "'\"a: b\"'"), bad("json.encode(0.0 / 0.0)", "json.encode")),
		doc("getPath", "json", "Looks up a value inside nested maps and lists by a path such as \"a.b.0.c\" (numbers are list positions), or by a list of steps when a key contains a dot. With a default, a path that leads nowhere gives the default; without one it is an error that says where the path stopped. A key that is present with the value null is not missing.",
			ex("{'a': {'b': [10, 20]}}.getPath('a.b.1')", "20"), ex("{'a': 1}.getPath('a.x.y', 'none')", "'none'"), ex("{'a.b': 5}.getPath(['a.b'])", "5"),
			bad("{'a': {}}.getPath('a.b')", "stopped at \"b\"")).sig("value.getPath(path) or value.getPath(path, default)"),
		doc("sha256", "hash", "The SHA-256 fingerprint of text or bytes, as 64 lower-case hexadecimal characters.", ex("'abc'.sha256()", "'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'"), ex("b'abc'.sha256() == 'abc'.sha256()", "true")),
		doc("base64.encodeUrl", "encoding", "Bytes as URL-safe base64 text (- and _ instead of + and /), without the = padding.", ex("base64.encodeUrl(b'\\xff\\xfe')", "'__4'")),
		doc("base64.decodeUrl", "encoding", "Bytes from URL-safe base64 text, with or without padding. Anything else is an error.", ex("base64.decodeUrl('__4') == b'\\xff\\xfe'", "true"), bad("base64.decodeUrl('a b')", "base64.decodeUrl")),
	}
}

// maxJSONBytes is the longest JSON text json.parse reads, whatever the text limit is: reading is about a hundred
// nanoseconds for each value, so this keeps one call to tens of milliseconds.
const maxJSONBytes = 512 << 10

// maxJSONDepth is how deeply JSON text may nest.
const maxJSONDepth = 64

// maxPathSteps is how many steps a path may have.
const maxPathSteps = 32

func dataFamily(l Limits) []cel.EnvOption {
	limit := unsigned(l.TextBytes)
	var out []cel.EnvOption
	for _, group := range [][]cel.EnvOption{
		function("json.parse", overload("json_parse_string", false, ts(cel.StringType), cel.DynType, func(a []ref.Val) (any, error) {
			return jsonParse(a[0], l.TextBytes)
		}, builds(cost.Scale(cost.Arg(0), 2), cost.Scale(cost.Arg(0), 8)))),
		function("json.encode", overload("json_encode_dyn", false, ts(cel.DynType), cel.StringType, func(a []ref.Val) (any, error) {
			return jsonEncode(a[0], l.TextBytes)
		}, builds(cost.Const(limit), cost.Arg(0)))),
		function("getPath",
			overload("dyn_getPath_dyn", true, ts(cel.DynType, cel.DynType), cel.DynType, func(a []ref.Val) (any, error) { return getPath(a, false) },
				reads(cost.Const(maxPathSteps))),
			overload("dyn_getPath_dyn_dyn", true, ts(cel.DynType, cel.DynType, cel.DynType), cel.DynType, func(a []ref.Val) (any, error) { return getPath(a, true) },
				reads(cost.Const(maxPathSteps)))),
		function("sha256",
			overload("string_sha256", true, ts(cel.StringType), cel.StringType, hashOf, builds(cost.Const(64), cost.Target())),
			overload("bytes_sha256", true, ts(cel.BytesType), cel.StringType, hashOf, builds(cost.Const(64), cost.Target()))),
		function("base64.encodeUrl", overload("base64_encodeUrl_bytes", false, ts(cel.BytesType), cel.StringType, func(a []ref.Val) (any, error) {
			b, ok := a[0].(types.Bytes)
			if !ok {
				return nil, errf("base64.encodeUrl", "needs bytes, and got %s", kindName(a[0]))
			}
			if base64.RawURLEncoding.EncodedLen(len(b)) > l.TextBytes {
				return nil, tooLong("base64.encodeUrl", "the result", l.TextBytes)
			}
			return base64.RawURLEncoding.EncodeToString(b), nil
		}, builds(cost.Sum(cost.Arg(0), cost.Arg(0)), cost.Arg(0)))),
		function("base64.decodeUrl", overload("base64_decodeUrl_string", false, ts(cel.StringType), cel.BytesType, func(a []ref.Val) (any, error) {
			text, err := textArg("base64.decodeUrl", a[0])
			if err != nil {
				return nil, err
			}
			text = strings.TrimRight(text, "=")
			if base64.RawURLEncoding.DecodedLen(len(text)) > l.TextBytes {
				return nil, tooLong("base64.decodeUrl", "the result", l.TextBytes)
			}
			out, derr := base64.RawURLEncoding.DecodeString(text)
			if derr != nil {
				return nil, errf("base64.decodeUrl", "this is not URL-safe base64 text")
			}
			return out, nil
		}, builds(cost.Arg(0), cost.Arg(0)))),
	} {
		out = append(out, group...)
	}
	return out
}

func hashOf(a []ref.Val) (any, error) {
	var data []byte
	switch x := a[0].(type) {
	case types.String:
		data = []byte(x)
	case types.Bytes:
		data = x
	default:
		return nil, errf("sha256", "needs text or bytes, and got %s", kindName(a[0]))
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func jsonParse(v ref.Val, limit int) (any, error) {
	text, err := textArg("json.parse", v)
	if err != nil {
		return nil, err
	}
	limit = min(limit, maxJSONBytes)
	if len(text) > limit {
		return nil, tooLong("json.parse", "the text", limit)
	}
	if nestingDepth(text) > maxJSONDepth {
		return nil, errf("json.parse", "the JSON is nested more than %d levels deep", maxJSONDepth)
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	out, err := readJSON(dec)
	if err != nil {
		return nil, err
	}
	if _, terr := dec.Token(); !errors.Is(terr, io.EOF) {
		return nil, errf("json.parse", "there is more than one JSON value in the text")
	}
	return out, nil
}

// readJSON reads one JSON value. Unlike the standard decoder into a map, it refuses an object that has the same
// key twice, because which of the two wins differs between JSON readers, and it keeps a number that is not
// whole as a decimal number.
func readJSON(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, errf("json.parse", "not valid JSON (%v)", err)
	}
	switch x := tok.(type) {
	case json.Delim:
		if x == '[' {
			return readJSONList(dec)
		}
		return readJSONObject(dec)
	case json.Number:
		return jsonNumber(x)
	}
	return tok, nil
}

func readJSONList(dec *json.Decoder) (any, error) {
	out := []any{}
	for dec.More() {
		item, err := readJSON(dec)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if _, err := dec.Token(); err != nil {
		return nil, errf("json.parse", "not valid JSON (%v)", err)
	}
	return out, nil
}

func readJSONObject(dec *json.Decoder) (any, error) {
	out := map[string]any{}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, errf("json.parse", "not valid JSON (%v)", err)
		}
		key, isText := keyTok.(string)
		if !isText {
			return nil, errf("json.parse", "not valid JSON (an object key must be text)")
		}
		if _, seen := out[key]; seen {
			return nil, hinted(errf("json.parse", "the key %q is written twice in one object", key), "readers disagree about which one wins, so write each key once")
		}
		item, err := readJSON(dec)
		if err != nil {
			return nil, err
		}
		out[key] = item
	}
	if _, err := dec.Token(); err != nil {
		return nil, errf("json.parse", "not valid JSON (%v)", err)
	}
	return out, nil
}

// jsonNumber turns a number into a whole number when it is written as one, and a decimal number when it is
// written with a point or an exponent (so 1.0 is a decimal number). A whole number too large for 64 bits is an
// error, never a decimal number that has lost digits.
func jsonNumber(n json.Number) (any, error) {
	written := string(n)
	if !strings.ContainsAny(written, ".eE") {
		whole, err := strconv.ParseInt(written, 10, 64)
		if err != nil {
			return nil, hinted(errf("json.parse", "the whole number %s does not fit in 64 bits", written),
				"JSON readers differ on numbers this large; send it as text (in quotes) and compare it as text")
		}
		return whole, nil
	}
	f, err := strconv.ParseFloat(written, 64)
	if err != nil {
		return nil, errf("json.parse", "the number %s is too large", written)
	}
	return f, nil
}

// nestingDepth is the deepest bracket nesting of JSON text, counted without reading strings.
func nestingDepth(text string) int {
	depth, deepest, inString, escaped := 0, 0, false, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case escaped:
			escaped = false
		case inString:
			escaped = c == '\\'
			inString = c != '"'
		case c == '"':
			inString = true
		case c == '[' || c == '{':
			depth++
			deepest = max(deepest, depth)
		case c == ']' || c == '}':
			depth--
		}
	}
	return deepest
}

func jsonEncode(v ref.Val, limit int) (any, error) {
	budget := limit
	native, err := toNative(v, &budget, 0)
	if err != nil {
		var ee *EvalError
		if errors.As(err, &ee) {
			return nil, errf("json.encode", "%s", ee.Message)
		}
		return nil, err
	}
	out, err := encodeJSON(native)
	if err != nil {
		return nil, errf("json.encode", "this value cannot be written as JSON (%v)", err)
	}
	if len(out) > limit {
		return nil, tooLong("json.encode", "the result", limit)
	}
	return string(out), nil
}

func getPath(a []ref.Val, withDefault bool) (any, error) {
	steps, err := pathSteps(a[1])
	if err != nil {
		return nil, err
	}
	found, stopped := walkPath(a[0], steps)
	if stopped < 0 {
		return found, nil
	}
	if withDefault {
		return a[2], nil
	}
	return nil, hinted(errf("getPath", "there is nothing at this path; it stopped at %q", stepText(steps[stopped])),
		"give a default as the second argument, or test with has(...)")
}

func stepText(step ref.Val) string {
	if s, ok := step.(types.String); ok {
		return string(s)
	}
	return fmt.Sprint(step.Value())
}

// pathSteps reads a path: text with dots, or a list of text and whole numbers.
func pathSteps(p ref.Val) ([]ref.Val, error) {
	var steps []ref.Val
	switch x := p.(type) {
	case types.String:
		if x == "" {
			return nil, errf("getPath", "the path is empty")
		}
		for _, part := range strings.Split(string(x), ".") {
			steps = append(steps, types.String(part))
		}
	case traits.Lister:
		steps = items(x)
	default:
		return nil, errf("getPath", "the path must be text such as \"a.b.0\" or a list of steps, and got %s", kindName(p))
	}
	if len(steps) == 0 || len(steps) > maxPathSteps {
		return nil, errf("getPath", "a path has between 1 and %d steps, and this has %d", maxPathSteps, len(steps))
	}
	for _, s := range steps {
		if _, isText := s.(types.String); !isText {
			if _, isInt := s.(types.Int); !isInt {
				return nil, errf("getPath", "each step must be text or a whole number, and got %s", kindName(s))
			}
		}
	}
	return steps, nil
}

// walkPath follows the steps; it returns the value and -1, or the position of the step where the path stopped.
func walkPath(root ref.Val, steps []ref.Val) (ref.Val, int) {
	cur := root
	for i, step := range steps {
		next, ok := stepInto(cur, step)
		if !ok {
			return nil, i
		}
		cur = next
	}
	return cur, -1
}

func stepInto(cur, step ref.Val) (ref.Val, bool) {
	switch c := cur.(type) {
	case traits.Mapper:
		if v, ok := c.Find(step); ok {
			return v, true
		}
		if s, isText := step.(types.String); isText {
			if n, err := strconv.ParseInt(string(s), 10, 64); err == nil {
				v, ok := c.Find(types.Int(n))
				return v, ok
			}
		}
	case traits.Lister:
		n, ok := listIndex(step)
		size, sized := c.Size().(types.Int)
		if ok && sized && n >= 0 && n < int64(size) {
			return c.Get(types.Int(n)), true
		}
	}
	return nil, false
}

func listIndex(step ref.Val) (int64, bool) {
	if n, ok := step.(types.Int); ok {
		return int64(n), true
	}
	s, ok := step.(types.String)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(string(s), 10, 64)
	return n, err == nil
}
