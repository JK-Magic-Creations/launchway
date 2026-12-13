package setup

import "strings"

// AppendOnlyTable is one of the tables that only ever grow: rows are added and read, never changed, and removed only where Erased
// says. The list (AppendOnly) is the one place they are named: the setup of the kernel's schema takes the rights to change them
// from every login, the sweep of a deleted Organization reads it to know which tables it removes rows from on the erase login and
// which it never touches, and the tests of both hold the database to it.
type AppendOnlyTable struct {
	// Name is the table, with its schema.
	Name string
	// Erased says the rows of an Organization that is being deleted are removed from it, by the sweep, on the erase login: that
	// login alone may delete from it (and read it), and only while the Organization is being deleted. A table that is not erased keeps every row for good (the
	// installation's trail, which holds the record that an Organization was erased): nobody may delete from it.
	Erased bool
}

// AppendOnly is the pinned list of the tables that only ever grow.
func AppendOnly() []AppendOnlyTable {
	return []AppendOnlyTable{
		{Name: "kernel.record_entries", Erased: true},
		{Name: "kernel.record_private", Erased: true},
		{Name: "kernel.cell_entries"},
	}
}

// appendOnlyArrays are the two SQL arrays a script is filled in with: every table that only grows, and the ones that are erased.
// The names are this package's own constants, never input.
func appendOnlyArrays() (all, erased string) {
	var a, e []string
	for _, t := range AppendOnly() {
		a = append(a, "'"+t.Name+"'")
		if t.Erased {
			e = append(e, "'"+t.Name+"'")
		}
	}
	return "ARRAY[" + strings.Join(a, ", ") + "]::text[]", "ARRAY[" + strings.Join(e, ", ") + "]::text[]"
}
