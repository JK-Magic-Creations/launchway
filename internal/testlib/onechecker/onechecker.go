// Package onechecker makes golang.org/x/tools/go/packages type-check one package at a time in a test binary that imports it.
//
// go/types has a data race between Checker.isComplete and Named.unpack when packages that share imported types are checked side by
// side (https://go.dev/issue/81122, open in go1.27.5). The loader takes the number of its checkers from GOMAXPROCS once, when it
// is initialised. Packages are initialised in the order of their import paths as their imports allow, so this package, which
// imports only the runtime and sorts before golang.org, is initialised first: it sets the limit to one, and the test package
// calls Restore, which runs after the loader was initialised.
package onechecker

import "runtime"

func init() { runtime.GOMAXPROCS(1) }

// Restore gives the program its default parallelism back. Call it from an init function of the test package.
func Restore() { runtime.SetDefaultGOMAXPROCS() }
