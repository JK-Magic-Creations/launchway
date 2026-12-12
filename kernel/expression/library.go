package expression

import (
	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// The naming rule for the functions this package adds (the ones from the cel-go libraries keep their names):
//
//   - A function that works on one value is a member function, written value.name(arguments), with a
//     lowerCamelCase verb or noun: text.trimPrefix("v"), list.chunk(2), when.addMonths(1).
//   - A function with no natural subject, or one that makes a value from text, lives in a lowercase
//     namespace: json.parse(text), semver.compare(a, b), base64.decodeUrl(text).
//   - A failure is an error that names the function and says what was wrong. No function returns an
//     empty or zero value to hide a failure; absence is spelled with optional values or a default argument.
//   - A function that may fail on input it cannot read has no "try" twin: write has(...) or optional
//     navigation around it instead.
//
// A namespace name cannot be used as the name of a value on any surface (see Namespaces).

// libraryError is the error of one of our functions.
type libraryError struct {
	msg   string
	hint  string
	cause error
}

func (e *libraryError) Error() string { return e.msg }

func (e *libraryError) Unwrap() error { return e.cause }

// impl is the Go side of one overload.
type impl func(args []ref.Val) (any, error)

// bind makes the declaration of one overload. Its arguments include the receiver when member is true.
func bind(id string, member bool, args []*cel.Type, ret *cel.Type, f impl) cel.FunctionOpt {
	bound := cel.FunctionBinding(func(vals ...ref.Val) ref.Val {
		out, err := f(vals)
		if err != nil {
			return types.WrapErr(err)
		}
		return types.DefaultTypeAdapter.NativeToValue(out)
	})
	if member {
		return cel.MemberOverload(id, args, ret, bound)
	}
	return cel.Overload(id, args, ret, bound)
}

// ts is shorthand for a list of types.
func ts(t ...*cel.Type) []*cel.Type { return t }

// library returns everything this package adds to the language, with the limits of one surface in force.
func library(l Limits) []cel.EnvOption {
	var out []cel.EnvOption
	for _, family := range []func(Limits) []cel.EnvOption{
		orderedFamily, keyReadFamily, listAddFamily, numberFamily, stringFamily, listFamily, regexFamily, dataFamily, encodeFamily, statsFamily, globFamily, globListFamily, semverFamily, timeFamily,
	} {
		out = append(out, family(l)...)
	}
	return append(out, libraryPrices(l))
}

// ownNames are the names of the functions this package adds: those the library's environment has and a bare
// one does not.
func ownNames(l Limits) map[string]bool {
	out := map[string]bool{}
	bare, err := cel.NewEnv()
	if err != nil {
		return out
	}
	e, err := newBase(library(l)...)
	if err != nil {
		return out
	}
	have := bare.Functions()
	for name := range e.Functions() {
		if _, standard := have[name]; !standard {
			out[name] = true
		}
	}
	return out
}
