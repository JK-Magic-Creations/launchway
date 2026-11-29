package engine

// compat says whether a build that knows only the migrations before one can
// keep running against a database that has it. See
// docs/development/migrations.md.
type compat int

const (
	// additive: older code keeps working. New tables, new columns that
	// are nullable or have a default, new indexes, and nothing that older
	// code would misread: no new meaning for old columns, no constraint
	// that older writes break. Event types and pipeline keys that older
	// code does not know are allowed from schema 8 on, because servers
	// from then on leave alone runs they do not fully understand (see
	// RunState.NotUnderstood).
	additive compat = iota + 1
	// breaking: code older than this migration must not run against the
	// database. Applying one raises the database's minimum code schema.
	breaking
)

func (c compat) String() string {
	if c == breaking {
		return "breaking"
	}
	return "additive"
}
