package expression

import (
	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
)

// One name for one job. The functions of the cel-go libraries that do the job of a function this package adds, but
// with narrower rules, are not available: lowerAscii and upperAscii change the letters A-Z only, where lower and
// upper change the letters of every alphabet by the same rule on every machine.
func replacementFor(name string) (string, bool) {
	switch name {
	case "lowerAscii":
		return "lower", true
	case "upperAscii":
		return "upper", true
	}
	return "", false
}

// disabledFunctions refuses a call of a function that is not available, and says which to use.
type disabledFunctions struct{}

func (disabledFunctions) Name() string { return "launchway.disabledFunctions" }

func (disabledFunctions) Validate(_ *cel.Env, _ cel.ValidatorConfig, a *celast.AST, issues *cel.Issues) {
	celast.PreOrderVisit(a.Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		if e.Kind() != celast.CallKind {
			return
		}
		if use, off := replacementFor(e.AsCall().FunctionName()); off {
			issues.ReportErrorAtID(e.ID(), "%s is not available here; use %s() instead, which changes the letters of every alphabet", e.AsCall().FunctionName(), use)
		}
	}))
}

// refused says whether a function is one that is not available.
func refused(name string) bool {
	_, off := replacementFor(name)
	return off
}
