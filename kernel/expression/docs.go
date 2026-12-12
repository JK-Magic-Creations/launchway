package expression

// Example is one worked example of a function. Expr is an expression written with literals only. Want
// is another expression that Expr must equal, or Fails is a part of the message Expr must fail with.
// The tests check and run every example, in the code and in docs/reference/expressions.md.
type Example struct {
	Expr  string
	Want  string
	Fails string
}

// FuncDoc documents one function or macro of the library.
type FuncDoc struct {
	Name string
	// Family groups the functions in the reference: language, conversion, strings, lists, maps, math,
	// sets, encoding, json, path, hash, semver, glob, time, optional, loops.
	Family string
	// Sig overrides the signature shown, which is otherwise built from the declaration. Macros need it.
	Sig string
	// Summary is one line in plain words.
	Summary  string
	Examples []Example
}

// allDocs is the documentation of every function and macro, one group per family.
func allDocs() []FuncDoc {
	var out []FuncDoc
	for _, group := range [][]FuncDoc{
		languageDocs1(), languageDocs2(), languageDocs3(), languageDocs4(), languageDocs5(), languageDocs6(),
		stringDocs(), listDocs(), dataDocs(), encodeDocs(), statsDocs(), globDocs(), semverDocs(), timeDocs(),
	} {
		out = append(out, group...)
	}
	return out
}

func doc(name, family, summary string, examples ...Example) FuncDoc {
	return FuncDoc{Name: name, Family: family, Summary: summary, Examples: examples}
}

func (d FuncDoc) sig(sig string) FuncDoc { d.Sig = sig; return d }

// ex is an example whose result must equal want.
func ex(expr, want string) Example { return Example{Expr: expr, Want: want} }

// bad is an example that must fail with a message containing fails.
func bad(expr, fails string) Example { return Example{Expr: expr, Fails: fails} }

// docFor finds the documentation of a function by name among all.
func docFor(all []FuncDoc, name string) (FuncDoc, bool) {
	for _, d := range all {
		if d.Name == name {
			return d, true
		}
	}
	return FuncDoc{}, false
}
