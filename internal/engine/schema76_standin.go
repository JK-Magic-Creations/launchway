package engine

// A stand-in for schema 76 while the branch that brings it (the dashboards) has not merged: it adds an empty
// migration only when none of the others has taken the number, so a merge that brings the real one makes this do
// nothing. The migration tests report an empty migration that a marker names, so a stand-in left in a release is seen.

// schemaStandIn76 is the number a stand-in takes.
const schemaStandIn76 = 76

func init() {
	if len(migrations) == schemaStandIn76-1 {
		migrations = append(migrations, migration{additive, "SELECT 1"})
	}
}
