package expression

import "testing"

func TestJSONFunctions(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{TextBytes: 500}), [][2]string{
		{`json.parse('{"b": 1, "a": [true, null, 2.5, "x"]}')`, `{"a":[true,null,2.5,"x"],"b":1}`},
		{`json.parse('[1, 9223372036854775807, -9223372036854775808, 1e2]')`, `[1,9223372036854775807,-9223372036854775808,100]`},
		{`json.parse('[1, 9223372036854775808]')`, "!does not fit in 64 bits"}, {`json.parse('-9223372036854775809')`, "!does not fit in 64 bits"},
		{`json.parse('{"a": 123456789012345678901234567890}')`, "!does not fit in 64 bits"},
		{`type(json.parse('1.0')) == double && type(json.parse('1')) == int && type(json.parse('1E2')) == double && type(json.parse('-0')) == int`, "true"},
		{`json.parse('{"a": 1, "a": 2}')`, `!the key "a" is written twice`}, {`json.parse('{"a": {"b": 1, "b": 1}}')`, `!the key "b" is written twice`},
		{`json.parse('[{"a": 1}, {"a": 2}]')`, `[{"a":1},{"a":2}]`}, {`json.parse('{"a": 1, "A": 2}')`, `{"A":2,"a":1}`},
		{`json.parse('  7  ') + 1`, "8"}, {`json.parse('{"a": {"b": 3}}').a.b`, "3"},
		{`json.parse('')`, "!not valid JSON"}, {`json.parse('1e999')`, "!too large"}, {`json.parse('[1e999]')`, "!too large"}, {`json.parse('{"a": 1e999}')`, "!too large"}, {`json.parse('{"a": 1,}')`, "!not valid JSON"}, {`json.parse('{} {}')`, "!more than one"},
		{`json.parse('[1] x')`, "!more than one"}, {`json.parse('` + repeat("[", 70) + repeat("]", 70) + `')`, "!nested more than 64"},
		{`json.parse('["` + repeat("a", 600) + `"]')`, "!longer than the 500 allowed"},
		{`json.parse('["[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[\\"[[[", 1]')`, `["[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[\"[[[",1]`},
		{`json.encode(build)`, `{"attempt":2,"id":"x9","labels":{"env":"prod","team":"core"}}`},
		{`json.encode([1u, 2.5, b'a', timestamp(0), duration('1s'), null, true, 'é<>&'])`, `[1,2.5,"YQ==","1970-01-01T00:00:00Z","1s",null,true,"é<>&"]`},
		{`json.encode(0.0 / 0.0)`, "!cannot be written as JSON"}, {`json.encode(1.0 / 0.0)`, "!cannot be written as JSON"},
		{`json.encode(optional.of(1))`, "!optional"}, {`json.encode({1: 'a'})`, "!text keys"},
		{`json.encode(lists.range(20).map(n, 'abcdefghijklmnopqrstuvwxyz'))`, "!bigger than the limit"},
		{`json.parse(json.encode(payload)) == payload`, "true"},
	})
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

func TestGetPath(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{"payload.getPath('items.1.name')", `two`}, {"payload.getPath(['items', 0, 'size'])", "5"}, {"payload.getPath('items.0')", `{"name":"one","size":5}`},
		{"build.getPath('labels.team')", `core`}, {"{'1': 'x'}.getPath('1')", `x`}, {"{1: 'x'}.getPath('1')", `x`}, {"{'a.b': 5}.getPath(['a.b'])", "5"},
		{"payload.getPath('items.9.name', 'dflt')", `dflt`}, {"payload.getPath('nope.deeper', 0)", "0"}, {"build.getPath('id.deeper', 'd')", `d`},
		{"payload.getPath('items.x', 1)", "1"}, {"payload.getPath('items.-1', 1)", "1"}, {"{'a': null}.getPath('a', 'd')", "null"},
		{"payload.getPath('items.5.name')", `!stopped at "5"`}, {"build.getPath('zzz')", `!stopped at "zzz"`}, {"build.getPath('')", "!empty"},
		{"build.getPath([])", "!between 1 and 32"}, {"build.getPath(1)", "!must be text"}, {"build.getPath([1.5])", "!text or a whole number"},
		{"build.getPath('" + repeat("a.", 40) + "a')", "!between 1 and 32"},
	})
}

func TestHashAndURLBase64(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{"''.sha256()", `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`}, {"b'abc'.sha256()", `ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad`},
		{"dyn(1).sha256()", "!cannot use"}, {"base64.encodeUrl(b'\\xfb\\xff')", `-_8`}, {"base64.decodeUrl('-_8') == b'\\xfb\\xff'", "true"},
		{"base64.decodeUrl('-_8=') == b'\\xfb\\xff'", "true"}, {"base64.decodeUrl('+/8')", "!not URL-safe"},
		{"base64.decode('aGk=') == b'hi'", "true"}, {"base64.encode(b'hi')", `aGk=`},
	})
}

func TestDataFunctionsRefuseWrongKinds(t *testing.T) {
	for _, fn := range []func() error{
		func() error { _, e := jsonParse(nil2(), 10); return e },
		func() error { _, e := hashOf([]refVal{nil2()}); return e },
		func() error { _, e := getPath([]refVal{nil2(), nil2(), nil2()}, true); return e },
	} {
		if fn() == nil {
			t.Error("a wrong kind was accepted")
		}
	}
}
