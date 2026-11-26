package engine

// Schema 71: the expressions of event sources and run triggers change language. Filters are CEL now and mappings and
// dedupe keys are expr (internal/expression); the small language that came before them is retired (see
// docs/reference/expressions.md). A definition saved in the old syntax is converted once, when the server starts, and
// its original text is kept for the record.

// schemaExpressions is the schema that brought it.
const schemaExpressions = 71

func init() {
	if len(migrations) != schemaExpressions-1 {
		panic("migration 71 must follow migrations 1 to 70")
	}
	migrations = append(migrations, expressionsMigration)
}

// 71: expr_version is 1 for a definition whose expressions are in the old syntax (every row that exists now) and 2
// once they are in CEL and expr; a server that writes a definition sets 2, and a row that an older server writes
// afterwards is 1 again, and is converted when a newer server next starts. expr_original holds the old text of the
// filter, the dedupe key and the mapping, as JSON, once they have been converted.
//
//	Compatibility: additive: new columns with defaults, ignored by an older server.
//	Downgrade: nothing to undo; an older server reads the converted text as it is, which it cannot parse, so a downgrade
//	  also needs the originals put back (the expr_original column holds them).
var expressionsMigration = migration{additive, `
ALTER TABLE event_sources ADD COLUMN expr_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE event_sources ADD COLUMN expr_original TEXT NOT NULL DEFAULT '';
ALTER TABLE run_triggers ADD COLUMN expr_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE run_triggers ADD COLUMN expr_original TEXT NOT NULL DEFAULT '';
`}
