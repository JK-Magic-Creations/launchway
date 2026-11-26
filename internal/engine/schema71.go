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
// once they are in CEL and expr. expr_sum is a fingerprint of the filter, the dedupe key and the mapping as a newer
// server wrote them, in the same statement as the text. A server that does not know schema 71 writes the text and not
// the fingerprint, so a row that an older server edited (or made, during a rolling update) no longer matches its
// fingerprint, and is treated as written in the old syntax: it is converted when a newer server next starts, and
// until then it is refused with an error and never read as the wrong language. expr_original holds the old text of the
// filter, the dedupe key and the mapping, as JSON, once they have been converted.
//
//	Compatibility: additive: new columns with defaults, ignored by an older server. (Every migration since 7 is
//	  additive, and this one is too: the fingerprint is what makes an edit by an older server visible.)
//	Downgrade: put the old text back from expr_original (see docs/reference/expressions.md) before starting an older
//	  server, which cannot read the converted text.
var expressionsMigration = migration{additive, `
ALTER TABLE event_sources ADD COLUMN expr_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE event_sources ADD COLUMN expr_sum TEXT NOT NULL DEFAULT '';
ALTER TABLE event_sources ADD COLUMN expr_original TEXT NOT NULL DEFAULT '';
ALTER TABLE run_triggers ADD COLUMN expr_version INTEGER NOT NULL DEFAULT 1;
ALTER TABLE run_triggers ADD COLUMN expr_sum TEXT NOT NULL DEFAULT '';
ALTER TABLE run_triggers ADD COLUMN expr_original TEXT NOT NULL DEFAULT '';
`}
