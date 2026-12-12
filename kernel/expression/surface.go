package expression

import (
	"fmt"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/interpreter/functions"
)

// Type is the type of a value an expression sees. The constructors below are the only way to make one,
// so that no other package needs the CEL library.
type Type struct{ t *cel.Type }

// BoolType is true or false.
func BoolType() Type { return Type{cel.BoolType} }

// StringType is text.
func StringType() Type { return Type{cel.StringType} }

// IntType is a whole number.
func IntType() Type { return Type{cel.IntType} }

// UintType is a whole number that is never negative.
func UintType() Type { return Type{cel.UintType} }

// DoubleType is a number with a decimal part.
func DoubleType() Type { return Type{cel.DoubleType} }

// BytesType is bytes.
func BytesType() Type { return Type{cel.BytesType} }

// TimestampType is a moment in time.
func TimestampType() Type { return Type{cel.TimestampType} }

// DurationType is a length of time.
func DurationType() Type { return Type{cel.DurationType} }

// AnyType is for data whose shape is not fixed (a parsed payload, for example).
func AnyType() Type { return Type{cel.DynType} }

// OptionalOf is the type of a value that may be absent: the caller may give nil for it, and the expression reads
// it with x.orValue(default), x.hasValue() or x.value().
func OptionalOf(item Type) Type { return Type{cel.OptionalType(item.t)} }

// ListOf is the type of a list whose items have type item.
func ListOf(item Type) Type { return Type{cel.ListType(item.t)} }

// MapOf is the type of a map from key to value.
func MapOf(key, value Type) Type { return Type{cel.MapType(key.t, value.t)} }

// String is the type as authors read it, for example "list(string)".
func (t Type) String() string {
	if t.t == nil {
		return "dyn"
	}
	return t.t.String()
}

// Result is the kind of answer a surface requires.
type Result int

// The kinds of answer. ResultAny accepts every answer.
const (
	ResultAny Result = iota
	ResultBool
	ResultString
	ResultStringList
	ResultMap
	ResultNumber
	// ResultScalar is text, a number or true/false: what one ${{ }} segment of a template may give.
	ResultScalar
)

// String says in words what the result kind is.
func (r Result) String() string {
	switch r {
	case ResultAny:
		return "any value"
	case ResultBool:
		return "true or false"
	case ResultString:
		return "text"
	case ResultStringList:
		return "a list of text"
	case ResultMap:
		return "a map"
	case ResultNumber:
		return "a number"
	case ResultScalar:
		return "text, a number or true or false"
	}
	return ""
}

// accepts reports whether an expression of type t may be used where r is required. A type that is
// only known at run time is accepted here and checked again when the answer exists.
func (r Result) accepts(t *cel.Type) bool {
	if r == ResultAny || t.Kind() == cel.DynKind || t.Kind() == cel.TypeParamKind {
		return true
	}
	switch r {
	case ResultBool:
		return t.IsAssignableType(cel.BoolType)
	case ResultString:
		return t.IsAssignableType(cel.StringType)
	case ResultStringList:
		return t.IsAssignableType(cel.ListType(cel.StringType)) || t.IsAssignableType(cel.ListType(cel.DynType))
	case ResultMap:
		return t.Kind() == cel.MapKind
	case ResultNumber:
		return t.IsAssignableType(cel.IntType) || t.IsAssignableType(cel.UintType) || t.IsAssignableType(cel.DoubleType)
	case ResultScalar:
		return ResultNumber.accepts(t) || ResultBool.accepts(t) || ResultString.accepts(t)
	}
	return false
}

// Var is a value an expression can read on a surface.
type Var struct {
	Name string
	Type Type
	// Doc is one line for the person writing the expression.
	Doc string
	// MaxEntries is the most entries a list or map (or a list or map inside a value of any shape) may have; the
	// static cost estimate of a loop over the value assumes it. Zero takes the surface's VarSize.
	MaxEntries uint64
	// MaxText is the most bytes any one text or bytes value in it may have; the static cost estimate of a call that
	// reads a text assumes it. Zero takes the surface's StringBytes. It is separate from MaxEntries: a payload of 2000
	// paths may hold a text of 6 KB.
	MaxText uint64
}

// Surface is a named place where expressions are used.
type Surface struct {
	name   string
	doc    string
	result Result
	vars   []Var
	limits Limits
	env    *cel.Env
	// table is the closed table of functions of the current version of the language (see table.go).
	table map[string]made
	// bindings are the implementations of the overloads, by id, for the calls whose work is charged before they run.
	bindings map[string]*functions.Overload
	// langs are the versions of the language this surface can check and run, by number: each with its own environment
	// and table, so that an expression saved under one version is run by that version's functions whatever later ones exist.
	langs map[int]*language
	names []string // every name an author may use, for suggestions
	own   map[string]bool
	// hasOptional is whether any value is declared with OptionalOf.
	hasOptional bool
}

// isIdentifier says whether text is letters, digits and _, not starting with a digit.
func isIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// DeclarationError is a fault in the declaration of a surface, found by NewSurface.
type DeclarationError struct {
	Surface string
	Message string
}

// Error names the surface and says what is wrong with it.
func (e *DeclarationError) Error() string { return fmt.Sprintf("surface %q: %s", e.Surface, e.Message) }

func declared(name, format string, args ...any) error {
	return &DeclarationError{Surface: name, Message: fmt.Sprintf(format, args...)}
}

// NewSurface makes a surface. The variables are the values expressions see there; the names of
// the library's namespaces (see Namespaces) and the words of the language cannot be used.
func NewSurface(name, doc string, result Result, vars []Var, limits Limits) (*Surface, error) {
	if strings.TrimSpace(name) == "" {
		return nil, declared(name, "a surface needs a name")
	}
	s := &Surface{name: name, doc: doc, result: result, vars: append([]Var(nil), vars...), limits: limits.filled()}
	if msg := s.limits.overMaximum(); msg != "" {
		return nil, declared(name, "%s", msg)
	}
	if err := s.checkSizes(); err != nil {
		return nil, err
	}
	sort.Slice(s.vars, func(i, j int) bool { return s.vars[i].Name < s.vars[j].Name })
	env, err := newEnv(s, true)
	if err != nil {
		return nil, declared(name, "%v", err)
	}
	s.env = env
	s.table = languageTable(LibraryVersion)
	s.bindings = bindingsByID(env)
	if err := checkTable(env, s.table); err != nil {
		return nil, declared(name, "%v", err)
	}
	s.langs = map[int]*language{LibraryVersion: {version: LibraryVersion, env: env, table: s.table, bindings: s.bindings}}
	s.names = s.knownNames()
	s.own = ownNames(s.limits)
	for _, v := range s.vars {
		s.hasOptional = s.hasOptional || v.Type.t.Kind() == cel.OpaqueKind && v.Type.t.TypeName() == "optional_type"
	}
	return s, nil
}

// Name is the name of the surface.
func (s *Surface) Name() string { return s.name }

// Limits are the limits in force on the surface, defaults filled in.
func (s *Surface) Limits() Limits { return s.limits }

// HeapFactor is how many times MemoryCeiling the heap of a process can be while an evaluation runs at the default
// collector setting (GOGC=100), which leaves garbage until the heap has doubled: a server that runs evaluations at the same
// time reserves HeapFactor * MemoryCeiling for each, or sets the collector's soft limit (debug.SetMemoryLimit) to match.
// A test holds the heap of the worst runs to the first at a collector set to be eager, and to the second at the default.
const HeapFactor = 2

// MemoryCeiling is the most memory one evaluation on this surface holds live, in bytes, counting what its calls make
// (Limits.MemoryBytes), the values handed in (Limits.ValueBytes) and the answer (Limits.ResultBytes), plus the
// working space of the one call that is running when the limit is reached (twice TextBytes). A test watches the worst
// runs (loops that split, reverse, flatten, sort, match and join, typed and through dyn) and holds what is live to it. A
// server that runs evaluations at the same time admits them by HeapFactor * MemoryCeiling (see HeapFactor); the package
// does not cap how many run at once.
func (s *Surface) MemoryCeiling() uint64 {
	l := s.limits
	return unsigned(l.MemoryBytes) + unsigned(l.ValueBytes) + unsigned(l.ResultBytes) + 2*unsigned(l.TextBytes)
}

// varEntries is the most entries the lists and maps of a value may have.
func (s *Surface) varEntries(name string) uint64 {
	for _, v := range s.vars {
		if v.Name == name && v.MaxEntries > 0 {
			return v.MaxEntries
		}
	}
	return s.limits.VarSize
}

// varText is the most bytes any one text of a value may have.
func (s *Surface) varText(name string) uint64 {
	for _, v := range s.vars {
		if v.Name == name && v.MaxText > 0 {
			return v.MaxText
		}
	}
	return unsigned(s.limits.StringBytes)
}

// checkSizes refuses a value declared to hold more than any surface may: more entries than the highest number of
// entries, or a text longer than this surface's longest single text. The functions that compare every item with every
// other take time that grows with the square of the size, so the number of entries is what keeps each call short.
func (s *Surface) checkSizes() error {
	top := MaxLimits()
	for _, v := range s.vars {
		if v.MaxEntries > top.VarSize {
			return declared(s.name, "the value %s is declared to hold up to %d entries, and the most any surface may have is %d", v.Name, v.MaxEntries, top.VarSize)
		}
		if v.MaxText > unsigned(s.limits.StringBytes) {
			return declared(s.name, "the value %s is declared to hold texts of up to %d bytes, and the longest single text this surface allows is %d (its StringBytes limit)", v.Name, v.MaxText, s.limits.StringBytes)
		}
	}
	return nil
}

// language is one version of the language on one surface: the environment its expressions are checked and run in, and its
// table of functions.
type language struct {
	version  int
	env      *cel.Env
	table    map[string]made
	bindings map[string]*functions.Overload
}

// LibraryVersions are the versions of the language this surface can check and evaluate, lowest first.
func (s *Surface) LibraryVersions() []int {
	out := make([]int, 0, len(s.langs))
	for v := range s.langs {
		out = append(out, v)
	}
	sort.Ints(out)
	return out
}

// addLanguage makes a later version of the language available on the surface, from the environment of the current one
// extended with changes (which may give an overload of the same id another implementation) and the table of functions
// of that version. The earlier versions are not touched.
func (s *Surface) addLanguage(version int, table map[string]made, changes ...cel.EnvOption) error {
	if _, ok := s.langs[version]; ok {
		return declared(s.name, "version %d of the language is already there", version)
	}
	env, err := s.env.Extend(changes...)
	if err != nil {
		return declared(s.name, "%v", err)
	}
	if err := checkTable(env, table); err != nil {
		return declared(s.name, "%v", err)
	}
	s.langs[version] = &language{version: version, env: env, table: table, bindings: bindingsByID(env)}
	return nil
}
