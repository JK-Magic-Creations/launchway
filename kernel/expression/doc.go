// Package expression is the one home of the expression language: CEL, checked when
// a rule is saved. Nothing else in the repository may evaluate expressions or render
// templates, and only this package may import the CEL library.
package expression
