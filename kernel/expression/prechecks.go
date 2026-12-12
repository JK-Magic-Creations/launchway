package expression

import (
	"fmt"
	"strings"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/interpreter/functions"
)

// Some calls of the libraries look at all of a text, or copy all of it into the error they give, though what they are
// for is short: a number, a time, a length of time, a name of a time zone, a key. The text they are given may be as long
// as the surface allows. These are the calls that are looked at before they run (or run by this package), so that the
// work and the allocation of one call do not depend on how long its text is.

const (
	// maxScalarText is the most bytes that text read as a number, a flag, a time or a length of time may have.
	maxScalarText = 256
	// maxZoneText is the most bytes the name of a time zone may have.
	maxZoneText = 64
	// maxPathText is the most bytes a path given to getPath as text may have.
	maxPathText = 4096
	// maxShownBytes is how much of a text an error shows.
	maxShownBytes = 40
)

// shown is the beginning of a text, as an error quotes it.
func shown(text string) string {
	if len(text) <= maxShownBytes {
		return text
	}
	cut := maxShownBytes
	for cut > 0 && text[cut]&0xC0 == 0x80 { // not in the middle of a character
		cut--
	}
	return text[:cut] + "..."
}

// preCheck refuses a call before it runs, from the values it was given.
type preCheck func(args []ref.Val, m *meter) error

// preChecks are the calls that are refused before they run, by overload id.
func preChecks(zoneOverloads []string) map[string]preCheck {
	out := map[string]preCheck{}
	for _, id := range []string{"string_to_int64", "string_to_uint64", "string_to_double", "string_to_bool", "string_to_timestamp", "string_to_duration"} {
		out[id] = scalarTextCheck
	}
	out["dyn_getPath_dyn"], out["dyn_getPath_dyn_dyn"] = pathTextCheck, pathTextCheck
	for _, id := range zoneOverloads {
		out[id] = zoneCheck
	}
	return out
}

// zoneOverloads are the overloads that take the name of a time zone: the library's own functions on a time that take a
// zone as their last argument.
func zoneOverloads(ids []string) []string {
	var out []string
	for _, id := range ids {
		if strings.HasSuffix(id, "_with_tz") || strings.HasSuffix(id, "_tz") {
			out = append(out, id)
		}
	}
	return out
}

func scalarTextCheck(args []ref.Val, _ *meter) error {
	if text, ok := args[0].(types.String); ok && len(text) > maxScalarText {
		return &libraryError{
			msg:  fmt.Sprintf("the text %q... is %d bytes long, and a number, a time or a length of time is never longer than %d", shown(string(text)), len(text), maxScalarText),
			hint: "check what is being converted",
		}
	}
	return nil
}

func pathTextCheck(args []ref.Val, _ *meter) error {
	if text, ok := args[1].(types.String); ok && len(text) > maxPathText {
		return &libraryError{
			msg:  fmt.Sprintf("the path %q... is %d bytes long, and a path is never longer than %d", shown(string(text)), len(text), maxPathText),
			hint: "give the steps as a list, or look the value up some other way",
		}
	}
	return nil
}

func zoneCheck(args []ref.Val, _ *meter) error {
	if text, ok := args[len(args)-1].(types.String); ok && len(text) > maxZoneText {
		return &libraryError{
			msg:  fmt.Sprintf("%q... is %d bytes long, and the name of a time zone is never longer than %d", shown(string(text)), len(text), maxZoneText),
			hint: "use a name such as America/Chicago, or an offset such as +02:00",
		}
	}
	return nil
}

// overrides are the calls this package runs in place of the library's, by overload id: the same answer, without the
// work or the allocation of the library's.
func overrides() map[string]*functions.Overload {
	return map[string]*functions.Overload{
		"index_map":               {Operator: "index_map", Binary: indexMap},
		"string_split_string_int": {Operator: "string_split_string_int", Function: splitLimited},
	}
}

// splitLimited is text.split(separator, limit). The library asks for room for as many parts as the limit says, up to one
// more than the length of the text, whatever the text holds: a limit of a million on a text with one part makes sixteen
// megabytes. A text never has more parts than its separator occurs plus one, so the limit is cut to that, and the answer is the same.
func splitLimited(args ...ref.Val) ref.Val {
	text, ok1 := args[0].(types.String)
	sep, ok2 := args[1].(types.String)
	limit, ok3 := args[2].(types.Int)
	if !ok1 || !ok2 || !ok3 {
		return types.NoSuchOverloadErr()
	}
	n := int64(limit)
	if n > 0 {
		n = min(n, int64(strings.Count(string(text), string(sep)))+1)
	}
	return types.NewStringList(types.DefaultTypeAdapter, strings.SplitN(string(text), string(sep), int(n)))
}

// indexMap is m[key]. The library's error for a key that is not there holds the key, however long it is.
func indexMap(m, key ref.Val) ref.Val {
	mapper, ok := m.(interface {
		Find(ref.Val) (ref.Val, bool)
	})
	if !ok {
		return types.NoSuchOverloadErr()
	}
	if found, ok := mapper.Find(key); ok {
		return found
	}
	if text, isText := key.(types.String); isText {
		return types.NewErr("no such key: %s", shown(string(text)))
	}
	return types.NewErr("no such key: %v", key)
}
