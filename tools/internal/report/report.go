// Package report turns an error into text for a report that a person reads: the findings a gate prints. It is
// the one place in the tools that reads the text of an error. Nothing may compare, match or branch on what it
// returns; the rules refuse the text of an error anywhere else, and the package is inside tools/internal, so
// product code cannot import it.
package report

// Text returns the text of an error, for a line of a report.
func Text(err error) string { return err.Error() }
