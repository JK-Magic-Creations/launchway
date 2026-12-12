package expression

import (
	"net/url"
	slashpath "path"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// Safe encodings, for text that goes into something other than this language: a shell word, a URL, a file path.
// What a person or a tool outside controls is data, and these are the one way to put data into those places.

func encodeDocs() []FuncDoc {
	return []FuncDoc{
		doc("shell.quote", "quote", "Text made safe to be one word of a command for a POSIX shell (sh, bash, dash, zsh): wrapped in single quotes, with each single quote inside written as '\\''. The shell reads it back as exactly the same text, whatever it holds (spaces, $, quotes, new lines). It is for a word on its own, not for text that is already inside quotes of any kind, a here-document or a backquote, and not for PowerShell or cmd.exe, which quote differently. A word that begins with - can still be taken as an option by the program that gets it: put -- before it. Text with a zero byte in it is an error, since a shell cannot hold one. Prefer passing data as an argument or an environment value; use this only where a command line has to be built as text.",
			ex("shell.quote('a b')", "\"'a b'\""), ex("shell.quote(\"it's\")", "\"'it'\\\\''s'\""), ex("shell.quote('$(rm -rf /)')", "\"'$(rm -rf /)'\""), ex("shell.quote('')", "\"''\""), bad("shell.quote('a\\x00b')", "zero byte")),
		doc("url.encode", "url", "Text made safe to be one part of a URL, such as a query value: every character except letters, digits, - . _ ~ becomes %XX (a space is %20), so / ? & = # and the like cannot change the shape of the URL.",
			ex("url.encode('a b&c=d/é')", "'a%20b%26c%3Dd%2F%C3%A9'"), ex("url.encode('')", "''")),
		doc("url.encodePath", "url", "Text made safe to be a path in a URL: like url.encode, but each / stays, so the folders stay folders. A folder written . or .. is an error, since the server that reads the URL would change folder at it, and an empty folder (a // or a / at the start or the end) is kept as written, not tidied: some servers read // as /, so tidy the path with path.join first when that matters.",
			ex("url.encodePath('a b/c?d')", "'a%20b/c%3Fd'"), ex("url.encodePath('a//b/')", "'a//b/'"), bad("url.encodePath('a/../b')", "folder")),
		doc("url.parse", "url", "Splits a URL into a map with scheme, host, port, path, query (a map from each name to the list of its values) and fragment, each written out the way it was sent, decoded. The URL must be absolute (have a scheme). A URL with a user name or password in it is an error, because it would be copied into logs.",
			ex("url.parse('https://example.com:8443/a%20b?x=1&x=2#top').host", "'example.com'"), ex("url.parse('https://example.com:8443/a%20b?x=1&x=2#top').port", "'8443'"),
			ex("url.parse('https://example.com/a%20b').path", "'/a b'"), ex("url.parse('https://e.com/?x=1&x=2').query.x", "['1', '2']"),
			bad("url.parse('https://user:pw@example.com/')", "user name or password"), bad("url.parse('/just/a/path')", "scheme")),
		doc("path.join", "path", "Joins the parts of a path with /, then tidies the result: a // or a . goes. It works on the text only and never looks at any file. A part that goes up a folder (a .. anywhere in it) is an error, and so is a part after the first that starts with /, since either can take the path out of the folder it is meant to stay in (use path.dir to go up on purpose, and path.inside to check a path stays in a folder).",
			ex("path.join(['a', 'b/', 'c'])", "'a/b/c'"), ex("path.join(['/a', 'b'])", "'/a/b'"), ex("path.join([])", "''"), bad("path.join(['a', '../c'])", "goes up a folder"), bad("path.join(['a', '/etc'])", "starts with /")),
		doc("path.inside", "path", "True when the path is the folder or is inside it, once both are tidied (a path that is not absolute is taken as being in the folder). It works on the text only: no file is looked at, so a link in the real folders can still lead out of the folder. Use it on the result of path.join, or on a path that came from outside, before using the path.",
			ex("path.inside('/work', 'a/b')", "true"), ex("path.inside('/work', '/work/a')", "true"), ex("path.inside('/work', '../etc')", "false"), ex("path.inside('/work', '/work2/a')", "false"), ex("path.inside('/work', '/work')", "true")),
		doc("path.base", "path", "The last part of a path (the file name). A path that ends in / loses the slash first; an empty path gives \".\".",
			ex("path.base('a/b/c.txt')", "'c.txt'"), ex("path.base('a/b/')", "'b'"), ex("path.base('')", "'.'")),
		doc("path.dir", "path", "A path without its last part (the folder it is in), tidied. A path with no folder gives \".\".",
			ex("path.dir('a/b/c.txt')", "'a/b'"), ex("path.dir('c.txt')", "'.'"), ex("path.dir('/c')", "'/'")),
		doc("path.ext", "path", "The ending of the file name from its last dot, dot included, or empty text if it has none.",
			ex("path.ext('a/b.tar.gz')", "'.gz'"), ex("path.ext('a/b')", "''")),
	}
}

func encodeFamily(l Limits) []cel.EnvOption {
	limit := unsigned(l.TextBytes)
	var out []cel.EnvOption
	for _, group := range [][]cel.EnvOption{
		function("shell.quote", overload("shell_quote_string", false, ts(cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
			return shellQuote(a[0], l.TextBytes)
		}, builds(cost.Const(limit), cost.Scale(cost.Arg(0), 4)))),
		function("url.encode", overload("url_encode_string", false, ts(cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
			return percentEncode("url.encode", a[0], l.TextBytes, false)
		}, builds(cost.Const(limit), cost.Scale(cost.Arg(0), 3)))),
		function("url.encodePath", overload("url_encodePath_string", false, ts(cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
			return percentEncode("url.encodePath", a[0], l.TextBytes, true)
		}, builds(cost.Const(limit), cost.Scale(cost.Arg(0), 3)))),
		function("url.parse", overload("url_parse_string", false, ts(cel.StringType), cel.DynType, func(a []ref.Val) (any, error) {
			return parseURL(a[0], l.TextBytes)
		}, builds(cost.Const(limit), cost.Scale(cost.Arg(0), 8)))),
		function("path.join", overload("path_join_list", false, ts(cel.ListType(cel.StringType)), cel.StringType, func(a []ref.Val) (any, error) {
			return pathJoin(a[0], l.TextBytes)
		}, builds(cost.Const(limit), cost.ElemTotal(cost.Arg(0))))),
		function("path.inside", overload("path_inside_string_string", false, ts(cel.StringType, cel.StringType), cel.BoolType, func(a []ref.Val) (any, error) {
			folder, err := textArg("path.inside", a[0])
			if err != nil {
				return nil, err
			}
			p, err := textArg("path.inside", a[1])
			if err != nil {
				return nil, err
			}
			return pathInside(folder, p), nil
		}, reads(cost.Arg(0), cost.Arg(1)))),
		pathFunction("path.base", "path_base_string", slashpath.Base),
		pathFunction("path.dir", "path_dir_string", slashpath.Dir),
		pathFunction("path.ext", "path_ext_string", slashpath.Ext),
	} {
		out = append(out, group...)
	}
	return out
}

// pathFunction is a function of one path that gives text no longer than the path (or a single dot).
func pathFunction(name, id string, f func(string) string) []cel.EnvOption {
	return function(name, overload(id, false, ts(cel.StringType), cel.StringType, func(a []ref.Val) (any, error) {
		text, err := textArg(name, a[0])
		if err != nil {
			return nil, err
		}
		return f(text), nil
	}, builds(cost.Sum(cost.Arg(0), cost.Const(1)), cost.Arg(0))))
}

func shellQuote(v ref.Val, limit int) (string, error) {
	text, err := textArg("shell.quote", v)
	if err != nil {
		return "", err
	}
	if strings.IndexByte(text, 0) >= 0 {
		return "", hinted(errf("shell.quote", "the text has a zero byte in it, which a shell cannot hold"), "send it as a file or encode it first, for example with base64.encode")
	}
	if len(text)+2+3*strings.Count(text, "'") > limit {
		return "", tooLong("shell.quote", "the result", limit)
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'", nil
}

const upperHex = "0123456789ABCDEF"

// percentEncode writes every byte except the unreserved ones (and the slash, for a path) as %XX.
func percentEncode(fn string, v ref.Val, limit int, keepSlash bool) (string, error) {
	text, err := textArg(fn, v)
	if err != nil {
		return "", err
	}
	if keepSlash {
		for _, segment := range strings.Split(text, "/") {
			if segment == "." || segment == ".." {
				return "", hinted(errf(fn, "the path has a %q folder, which the server that reads the URL would take as an instruction to change folder", segment),
					"leave it out, or tidy the path with path.join first")
			}
		}
	}
	size := 0
	for i := 0; i < len(text); i++ {
		if unreserved(text[i], keepSlash) {
			size++
		} else {
			size += 3
		}
	}
	if size > limit {
		return "", tooLong(fn, "the result", limit)
	}
	var out strings.Builder
	out.Grow(size)
	for i := 0; i < len(text); i++ {
		if c := text[i]; unreserved(c, keepSlash) {
			out.WriteByte(c)
		} else {
			out.WriteByte('%')
			out.WriteByte(upperHex[c>>4])
			out.WriteByte(upperHex[c&15])
		}
	}
	return out.String(), nil
}

func unreserved(c byte, keepSlash bool) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 || keepSlash && c == '/'
}

func parseURL(v ref.Val, limit int) (any, error) {
	text, err := textArg("url.parse", v)
	if err != nil {
		return nil, err
	}
	if len(text) > limit {
		return nil, tooLong("url.parse", "the URL", limit)
	}
	u, perr := url.Parse(text)
	switch {
	case perr != nil:
		return nil, hinted(errf("url.parse", "this is not a URL"), "write it like https://host/path?name=value")
	case u.Scheme == "" || u.Host == "" && u.Opaque == "":
		return nil, hinted(errf("url.parse", "the URL has no scheme"), "write it like https://host/path?name=value")
	case u.User != nil:
		return nil, hinted(errf("url.parse", "the URL has a user name or password in it"), "keep credentials out of URLs; pass them separately")
	}
	query := map[string]any{}
	for name, values := range u.Query() {
		list := make([]any, len(values))
		for i, x := range values {
			list[i] = x
		}
		query[name] = list
	}
	return map[string]any{"scheme": u.Scheme, "host": u.Hostname(), "port": u.Port(), "path": u.Path, "query": query, "fragment": u.Fragment}, nil
}

func pathJoin(v ref.Val, limit int) (any, error) {
	items, err := listArg("path.join", v)
	if err != nil {
		return nil, err
	}
	parts, total := []string{}, 0
	for i := int64(0); i < sizeOf(items); i++ {
		text, ok := items.Get(types.Int(i)).(types.String)
		if !ok {
			return nil, errf("path.join", "needs a list of text")
		}
		if err := checkJoinPart(i, string(text)); err != nil {
			return nil, err
		}
		total += len(text) + 1
		if total > limit {
			return nil, tooLong("path.join", "the result", limit)
		}
		parts = append(parts, string(text))
	}
	return slashpath.Join(parts...), nil
}

// checkJoinPart refuses a part of a path that would take the result out of the folder the earlier parts name: a part
// that is a .. folder anywhere in it, or one that starts at the root (a part after the first that starts with /).
func checkJoinPart(index int64, part string) error {
	for _, element := range strings.Split(part, "/") {
		if element == ".." {
			return hinted(errf("path.join", "the part %q goes up a folder with .., which could leave the folder the path is meant to stay in", part),
				"use path.dir(x) to go up a folder on purpose, and path.inside(folder, x) to check that a path stays inside a folder")
		}
	}
	if index > 0 && strings.HasPrefix(part, "/") {
		return hinted(errf("path.join", "the part %q starts with /, which would start the path over at the root and drop the parts before it", part),
			"write the part without the leading /, and check the result with path.inside(folder, x)")
	}
	return nil
}

// pathInside says whether path is the folder, or is inside it, once both are tidied. A path that is not absolute is
// taken as being in the folder. It works on the text only: no file is looked at, and a link in the real
// folders can still lead out.
func pathInside(folder, p string) bool {
	base := slashpath.Clean(folder)
	full := slashpath.Clean(p)
	if !slashpath.IsAbs(p) {
		full = slashpath.Clean(slashpath.Join(base, p))
	}
	if full == base {
		return true
	}
	if base == "/" {
		return strings.HasPrefix(full, "/")
	}
	return strings.HasPrefix(full, base+"/")
}
