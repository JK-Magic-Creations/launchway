package engine

// Schema 73: the audit trail is a hash chain. Each entry stores the hash of the entry before it, so an entry that was
// changed, removed or put in the middle breaks the chain from there on and a check reports the first break (see
// docs/guide/history.md).

// schemaAuditChain is the schema that brought it.
const schemaAuditChain = 73

func init() {
	if len(migrations) != schemaAuditChain-1 {
		panic("migration 73 must follow migrations 1 to 72")
	}
	migrations = append(migrations, auditChainMigration)
}

// 73: audit.prev_hash and audit.hash are empty for an entry that is not chained yet. The server chains the entries
// that exist when it first starts on this schema, from a fixed genesis value in the order of their ids, and each entry
// it writes after that. An entry an older server writes during a rolling update has no hash until a newer server
// chains it, which it does before it appends its own.
//
//	Compatibility: additive: two columns with defaults, ignored by an older server.
//	Downgrade: nothing to undo; entries an older server appends are chained when a newer one next writes.
var auditChainMigration = migration{additive, `
ALTER TABLE audit ADD COLUMN prev_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE audit ADD COLUMN hash TEXT NOT NULL DEFAULT '';
`}
