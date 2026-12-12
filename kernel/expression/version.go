package expression

import (
	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/ext"
)

// LibraryVersion is the version of the language and its function library. It is recorded with every checked
// expression (Checked.LibraryVersion) and must be stored with the text of an expression that is saved, so that a
// later release can tell which rules the expression was written and saved under.
//
// The rule: nothing that an expression written under an existing LibraryVersion means or gives may change
// under that version. A release that changes what any function gives, what any expression is refused for, or
// what any limit costs, raises LibraryVersion, keeps the old rules evaluable (SupportedLibraryVersions lists the
// versions this release evaluates) or lists in its notes the saved expressions that the change affects. A new
// function that makes no existing expression mean something else does not raise it. A golden corpus per version
// (testdata/corpus_v1.txt for version 1) holds at least 150 expressions with their exact results, and a test
// fails when a result differs from it, so a change cannot happen by accident.
const LibraryVersion = 1

// SupportedLibraryVersions are the versions of the language this release can check and evaluate.
func SupportedLibraryVersions() []int { return []int{LibraryVersion} }

// The version of each cel-go library, and of the cost model, that LibraryVersion 1 is made of. They are pinned
// here, not left at the newest, so that upgrading cel-go cannot change what an expression means: a test compares
// each pin with the newest version of the pinned release, and an upgrade that adds functions fails it until the
// new functions are looked at and the pin is raised together with LibraryVersion.
const (
	pinOptional       = 4
	pinStrings        = 5
	pinMath           = 2
	pinLists          = 5
	pinSets           = 2
	pinEncoders       = 0
	pinRegex          = 2
	pinBindings       = 2
	pinComprehensions = 2
	pinCostModel      = 3
)

// extensions are the cel-go libraries enabled on every surface, each at its pinned version. Encoders is held at
// version 0 (base64 only): the product has one JSON implementation of its own (json.parse and json.encode), and no
// YAML. The checks that give an error for text only the library understands (the clauses of text.format) are
// included when validate is true.
func extensions(validate bool) []cel.EnvOption {
	strings := []ext.StringsOption{ext.StringsVersion(pinStrings)}
	if validate {
		strings = append(strings, ext.StringsValidateFormatCalls(true))
	}
	return []cel.EnvOption{
		cel.OptionalTypes(cel.OptionalTypesVersion(pinOptional)),
		ext.Strings(strings...),
		ext.Math(ext.MathVersion(pinMath)),
		ext.Lists(ext.ListsVersion(pinLists)),
		ext.Sets(ext.SetsVersion(pinSets)),
		ext.Encoders(ext.EncodersVersion(pinEncoders)),
		ext.Regex(ext.RegexVersion(pinRegex)),
		ext.Bindings(ext.BindingsVersion(pinBindings)),
		ext.TwoVarComprehensions(ext.TwoVarComprehensionsVersion(pinComprehensions)),
		cel.CostModelVersion(pinCostModel),
	}
}
