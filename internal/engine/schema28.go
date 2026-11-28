package engine

// Schema 28 belongs to another branch that has not merged. Until it does,
// this build holds an empty stand-in so that the number after it, 29 (variables
// at levels, schema29.go), is the number it will have when both are merged.
// 28 is a reserved empty number and the only one allowed: released builds
// (v0.2.0, v0.2.1 and the candidates after them) all recorded it, so it cannot
// be given a meaning now. Nothing else may be empty on main; see
// reservedEmptyMigrations and docs/development/migrations.md.

// schemaStandIn28 is the number held for that branch.
const schemaStandIn28 = 28

func init() {
	if len(migrations) != schemaStandIn28-1 {
		panic("the stand-in for migration 28 must follow migrations 1 to 27")
	}
	migrations = append(migrations, migration{additive, ``})
}

// reservedEmptyMigrations are the numbers of migrations that are empty on
// purpose and for good, with the reason. The migration-order test refuses any
// other empty migration, and refuses a change to this list that is not
// matched by this file: a stand-in must never be merged, because a database
// that records an empty number never runs the real migration that takes it
// over (the 57 that reached production empty is why schema_repair.go exists).
var reservedEmptyMigrations = map[int]string{
	schemaStandIn28: "recorded by every release so far; the branch that owned it never merged",
}
