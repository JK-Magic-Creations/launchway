package expression

import "fmt"

// A field of a definition takes one language, and the schema says which. The
// checks below are what the validators of those fields call; they refuse the
// wrong language before anything runs, and say which language the field takes
// and why.

// FieldKind is what a field's expression is for.
type FieldKind int

const (
	// Decides is a field whose expression answers yes or no (a filter, a condition): CEL.
	Decides FieldKind = iota
	// Produces is a field whose expression makes a value (a mapping, a dedupe key, a name, message text): expr.
	Produces
)

// LanguageOf is the language a kind of field takes.
func LanguageOf(k FieldKind) Language {
	if k == Decides {
		return CEL
	}
	return Expr
}

func (k FieldKind) why() string {
	if k == Decides {
		return "CEL, because it decides yes or no"
	}
	return "expr, because it makes a value"
}

// Check reports what is wrong with the expression of a field, in words. what
// names the field (for example "the filter"). A wrong language is named as
// such when the text would have compiled in the other one.
func Check(env *Env, k FieldKind, what, text string) error {
	var err, other error
	if k == Decides {
		_, err = CompileDecision(env, text)
		_, other = CompileValue(env, text)
	} else {
		_, err = CompileValue(env, text)
		_, other = CompileDecision(env, text)
	}
	if err == nil {
		return nil
	}
	if other == nil && checkText(text) == nil {
		return fmt.Errorf("%s takes %s, and this is written in the other language (%s): %v", what, k.why(), otherOf(k), err)
	}
	return fmt.Errorf("%s takes %s: %v", what, k.why(), err)
}

func otherOf(k FieldKind) Language {
	if k == Decides {
		return Expr
	}
	return CEL
}
