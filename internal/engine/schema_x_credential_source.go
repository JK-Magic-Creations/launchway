package engine

// Schema 89: how a credential was made. A session, an API token and an SSH key each say whether the person who made
// it signed in as a built-in account ("local") or through the identity provider ("provider"), so that a built-in
// role can only ever come from a credential the built-in account itself made, whatever name a provider person has.
// An API token also says who minted it when someone made it for a service account or a repository.
//
// The migration file sorts after every schema_wall_*.go file because init functions run in file-name order.
// To renumber (this file was written when the last schema was 88, and is to become 91 when 89 and 90 are merged):
// change schemaCredentialSource here and its panic text, store.CredentialSourceSchema (internal/store/env.go), the lists and literals named in schema_wall_pulls.go
// (migrations_order_test.go, upgrade_33_final_test.go, compat_releases_test.go, wall_test.go), the literal of
// upgrade_credential_source_test.go, and the "previous schema" its test opens.

// schemaCredentialSource is the schema that brought it.
const schemaCredentialSource = 89

func init() {
	if len(migrations) != schemaCredentialSource-1 {
		panic("migration 89 must follow migrations 1 to 88")
	}
	migrations = append(migrations, credentialSourceMigration)
}

// 89: four columns with a constant default, each a change of the catalogue only (no rewrite of the rows, so none takes
// more than a moment under the lock timeout). The default is ”, which means "not yet sorted": such a credential gets
// no built-in role and is refused for a name a built-in account holds, until the start-up step
// (store.Env.SortCredentialSources) has decided each row. The tables are Scoped already: base_id leads their keys
// and indexes, and the contract steps that rebuild them (store/contract*.go) carry the new columns.
//
//	Compatibility: additive: new columns with defaults.
//	Downgrade: nothing to undo; the older server ignores the columns, and what it makes is sorted at the next start of
//	this one (a row it makes under a built-in account's name is revoked then, not guessed at).
var credentialSourceMigration = migration{additive, `
ALTER TABLE sessions ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN minted_by TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_keys ADD COLUMN source TEXT NOT NULL DEFAULT '';
`}
