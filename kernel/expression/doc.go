// Package expression is the one expression language of the product: CEL, checked when a person
// saves it and evaluated when it runs.
//
// A Surface is a named place where expressions are used (for example "step condition"). It lists
// the values an expression can see there, with their types, and the kind of result it must give.
// Modules register surfaces; the kernel ships none.
//
// There are two phases, and they have two types so they cannot be confused:
//
//   - Check(surface, text) at save time turns text into a Checked, or returns Problems with a
//     line, a column, a message in plain words and, where cheap, a suggestion.
//   - Checked.Eval(ctx, values) at run time gives a Value or an error.
//
// Template turns text with ${{ ... }} segments into a checked template whose result is a string.
// It is the only templating in the product.
//
// Every surface has the same function library (see docs/reference/expressions.md and Describe) and the
// same safety limits (see Limits). An expression can do no input or output, cannot read a clock
// unless the surface passes a time in, and always gives the same answer for the same values.
//
// What a function costs for real is held to what it is charged by two tests. The allocation of every function of the table
// is held to its charge in `make check` (table_ratio_test.go). Its time is held to its steps by a periodic check that is
// not a gate, `make timing` (table_timing_test.go, the variable LAUNCHWAY_TIMING), which runs on a quiet machine, one test at a time, and
// takes the median of nine runs: run it when a function or a price changes, and from time to time besides.
//
// This is the only package that may import the CEL library; a rule in quality/rules.json keeps it so.
package expression
