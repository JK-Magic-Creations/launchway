package pipelines

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

func entryOf(path string) ManifestEntry {
	return ManifestEntry{Path: path, Size: 1, SHA256: strings.Repeat("ab", 32), Mode: 0o644}
}

// A list of the files of an artifact is held to the plain shape the Station is held to: relative paths that stay in the workspace, each
// once, with a size, a digest and a mode that mean something, and no more files than the setting allows.
func TestTheManifestOfAnArtifactIsHeldToItsShape(t *testing.T) {
	long := strings.Repeat("a", manifestPathBound+1)
	bad := entryOf("dist/a.txt")
	for name, c := range map[string]struct {
		m    []ManifestEntry
		want string
	}{
		"a plain list":                 {[]ManifestEntry{entryOf("dist/a.txt"), entryOf("dist/b.txt")}, ""},
		"no files":                     {nil, ""},
		"more files than the setting":  {[]ManifestEntry{entryOf("a"), entryOf("b"), entryOf("c")}, dropTooMany},
		"an absolute path":             {[]ManifestEntry{entryOf("/etc/passwd")}, dropManifest},
		"a path that leaves the tree":  {[]ManifestEntry{entryOf("a/../../b")}, dropManifest},
		"an empty path":                {[]ManifestEntry{entryOf("")}, dropManifest},
		"a path that is too long":      {[]ManifestEntry{entryOf(long)}, dropManifest},
		"a path with a control byte":   {[]ManifestEntry{entryOf("a\x00b")}, dropManifest},
		"a path that is not text":      {[]ManifestEntry{entryOf("a\xffb")}, dropManifest},
		"the same path twice":          {[]ManifestEntry{entryOf("a"), entryOf("a")}, dropManifest},
		"a negative size":              {[]ManifestEntry{{Path: "a", Size: -1, SHA256: bad.SHA256, Mode: 0o644}}, dropManifest},
		"a digest that is not SHA-256": {[]ManifestEntry{{Path: "a", Size: 1, SHA256: "xyz", Mode: 0o644}}, dropManifest},
		"an upper-case digest":         {[]ManifestEntry{{Path: "a", Size: 1, SHA256: strings.ToUpper(bad.SHA256), Mode: 0o644}}, dropManifest},
		"a mode with the special bits": {[]ManifestEntry{{Path: "a", Size: 1, SHA256: bad.SHA256, Mode: 0o4755}}, ""},
		"a backslash":                  {[]ManifestEntry{entryOf(`a\b`)}, dropManifest},
		"a path that is not clean":     {[]ManifestEntry{entryOf("a//b")}, dropManifest},
		"a dot segment":                {[]ManifestEntry{entryOf("a/./b")}, dropManifest},
		"a dot-dot segment":            {[]ManifestEntry{entryOf("a/../b")}, dropManifest},
		"a trailing slash":             {[]ManifestEntry{entryOf("a/")}, dropManifest},
		"leaving at the start":         {[]ManifestEntry{entryOf("../outside")}, dropManifest},
		"the dot":                      {[]ManifestEntry{entryOf(".")}, dropManifest},
		"the dot-dot":                  {[]ManifestEntry{entryOf("..")}, dropManifest},
		"a line feed in a path":        {[]ManifestEntry{entryOf("a\nb")}, dropManifest},
		"a delete character":           {[]ManifestEntry{entryOf("a\x7fb")}, dropManifest},
		"a C1 control character":       {[]ManifestEntry{entryOf("a\u0085b")}, dropManifest},
		"a right-to-left override":     {[]ManifestEntry{entryOf("a\u202egpj.exe")}, dropManifest},
		"a bidirectional isolate":      {[]ManifestEntry{entryOf("a\u2066b")}, dropManifest},
		"a left-to-right mark":         {[]ManifestEntry{entryOf("a\u200eb")}, dropManifest},
		"a zero-width space":           {[]ManifestEntry{entryOf("a\u200bb")}, dropManifest},
		"a zero-width joiner":          {[]ManifestEntry{entryOf("a\u200db")}, dropManifest},
		"a word joiner":                {[]ManifestEntry{entryOf("a\u2060b")}, dropManifest},
		"a byte order mark":            {[]ManifestEntry{entryOf("\ufeffa")}, dropManifest},
		"a line separator":             {[]ManifestEntry{entryOf("a\u2028b")}, dropManifest},
		"a paragraph separator":        {[]ManifestEntry{entryOf("a\u2029b")}, dropManifest},
		"a letter of another script":   {[]ManifestEntry{entryOf("dist/\u00e9t\u00e9.txt")}, ""},
		"a negative mode":              {[]ManifestEntry{{Path: "a", Size: 1, SHA256: bad.SHA256, Mode: -1}}, dropManifest},
	} {
		if got := checkManifest(c.m, 2); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A mode is kept as its permission bits: setuid, setgid and sticky are not kept, whatever the Station said.
func TestAModeIsCutToItsPermissionBits(t *testing.T) {
	m := []ManifestEntry{{Path: "a", Size: 1, SHA256: strings.Repeat("ab", 32), Mode: 0o6755}}
	if got := checkManifest(m, 1); got != "" || m[0].Mode != 0o755 {
		t.Errorf("%q, mode %o", got, m[0].Mode)
	}
}

// The text of a log keeps its line feeds and tabs and loses every other control character.
func TestTheTextOfALogLosesItsControlCharacters(t *testing.T) {
	in := "ok\nline\ttab\x00nul\x1b[31mred\x07\rcr\x7fdel\u0085c1\u009fc1 caf\u00e9 \u2028"
	want := "ok\nline\ttab\ufffdnul\ufffd[31mred\ufffd\ufffdcr\ufffddel\ufffdc1\ufffdc1 caf\u00e9 \u2028"
	if got := plainText(in); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// A read of a log gives the part it was asked for: the Range header first, then the last bytes, then a length from an offset, never more
// than the bound of one read; a start at the end is an empty answer and one past the end is refused.
func TestAReadOfALogGivesThePartItWasAskedFor(t *testing.T) {
	const total = 100
	for name, c := range map[string]struct {
		want         api.ByteRange
		in           LogRead
		start, count int64
		ok           bool
	}{
		"the whole log":               {api.ByteRange{}, LogRead{}, 0, total, true},
		"a length from an offset":     {api.ByteRange{}, LogRead{Offset: 10, Length: 20}, 10, 20, true},
		"a length past the end":       {api.ByteRange{}, LogRead{Offset: 90, Length: 50}, 90, 10, true},
		"from an offset to the end":   {api.ByteRange{}, LogRead{Offset: 40}, 40, 60, true},
		"the end of the log":          {api.ByteRange{}, LogRead{Offset: total}, total, 0, true},
		"past the end":                {api.ByteRange{}, LogRead{Offset: total + 1}, 0, 0, false},
		"the last bytes":              {api.ByteRange{}, LogRead{Tail: 30, Offset: 5}, 70, 30, true},
		"more last bytes than there":  {api.ByteRange{}, LogRead{Tail: 500}, 0, total, true},
		"a range replaces the query":  {api.ByteRange{Set: true, First: 1, Last: 2}, LogRead{Offset: 50, Tail: 5}, 1, 2, true},
		"a range that is not in":      {api.ByteRange{Set: true, First: total, Last: -1}, LogRead{}, 0, 0, false},
		"the last bytes of a range":   {api.ByteRange{Set: true, Suffix: 4}, LogRead{}, total - 4, 4, true},
		"a log of nothing, asked for": {api.ByteRange{}, LogRead{Tail: 10}, 0, 0, true},
	} {
		size := int64(total)
		if name == "a log of nothing, asked for" {
			size = 0
		}
		start, count, ok := logPart(size, c.want, c.in)
		if start != c.start || count != c.count || ok != c.ok {
			t.Errorf("%s: %d, %d, %v; want %d, %d, %v", name, start, count, ok, c.start, c.count, c.ok)
		}
	}
	if _, count, _ := logPart(MaxLogRead*3, api.ByteRange{}, LogRead{}); count != MaxLogRead {
		t.Errorf("one read of a long log gave %d bytes, want the bound %d", count, MaxLogRead)
	}
}

// A piece of a log that stops part of the way through a character is cut back to the last whole one; a piece that does not, and bytes
// that are no text at all, are left alone.
func TestAPieceOfALogIsCutToWholeCharacters(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"a cut character":        {"a\xc3", "a"},
		"two bytes of three":     {"a\xe2\x82", "a"},
		"only a cut character":   {"\xe2\x82", ""},
		"whole characters":       {"a\u00e9", "a\u00e9"},
		"bytes that are no text": {"a\xff\xfe", "a\xff\xfe"},
		"only continuations":     {"\x80\x80\x80\x80\x80", "\x80\x80\x80\x80\x80"},
		"nothing":                {"", ""},
	} {
		if got := whole([]byte(c.in)); string(got) != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
