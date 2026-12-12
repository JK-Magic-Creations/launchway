package expression

import (
	"errors"
	"fmt"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// errf makes the error of the function name: "name: what was wrong".
func errf(name, format string, args ...any) error {
	return &libraryError{msg: name + ": " + fmt.Sprintf(format, args...)}
}

// hinted adds a hint, which says what to do, to an error made by errf.
func hinted(err error, hint string) error {
	var le *libraryError
	if errors.As(err, &le) {
		le.hint = hint
	}
	return err
}

func kindName(v ref.Val) string { return v.Type().TypeName() }

func textArg(fn string, v ref.Val) (string, error) {
	if s, ok := v.(types.String); ok {
		return string(s), nil
	}
	return "", errf(fn, "needs text, and got %s", kindName(v))
}

func intArg(fn string, v ref.Val) (int64, error) {
	if n, ok := v.(types.Int); ok {
		return int64(n), nil
	}
	return 0, errf(fn, "needs a whole number, and got %s", kindName(v))
}

func listArg(fn string, v ref.Val) (traits.Lister, error) {
	if l, ok := v.(traits.Lister); ok {
		return l, nil
	}
	return nil, errf(fn, "needs a list, and got %s", kindName(v))
}

func mapArg(fn string, v ref.Val) (traits.Mapper, error) {
	if m, ok := v.(traits.Mapper); ok {
		return m, nil
	}
	return nil, errf(fn, "needs a map, and got %s", kindName(v))
}

// items returns the values of a list.
func items(l traits.Lister) []ref.Val {
	n, ok := l.Size().(types.Int)
	if !ok {
		return nil
	}
	out := make([]ref.Val, 0, n)
	for i := types.Int(0); i < n; i++ {
		out = append(out, l.Get(i))
	}
	return out
}

// tooLong reports an input or result over the limit on the text one function may build.
func tooLong(fn string, what string, limit int) error {
	return hinted(errf(fn, "%s is longer than the %d allowed", what, limit), "work on less data")
}
