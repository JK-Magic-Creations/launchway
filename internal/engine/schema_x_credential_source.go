package engine

import "github.com/jk-magic-creations/launchway/internal/store"

// The decision for the rows that exist at the upgrade is store.SortSourceSQL.

// Schema 90: how a credential was made. A session, an API token and an SSH key each say whether the person who made
// it signed in as a built-in account ("local") or through the identity provider ("provider"), so that a built-in
// role can only ever come from a credential the built-in account itself made, whatever name a provider person has.
// An API token also says who minted it when someone made it for a service account or a repository.
//
// The migration file sorts after every schema_wall_*.go file because init functions run in file-name order.
//
// NUMBER. This migration was written in a tree whose last schema is 89, with schema 90 to come from another branch
// that merges first. It is numbered 90 here, because migrations are numbered by position and a gap would be a
// stand-in that skips a real migration. When that branch is merged, renumber to 91: schemaCredentialSource and the
// panic text here; the two lists and literals named in schema_wall_pulls.go and schema_wall_rest_of_git.go
// (migrations_order_test.go, upgrade_33_final_test.go, compat_releases_test.go, wall_test.go); and the "previous
// schema" literal of upgrade_credential_source_test.go. Nothing else names the number.

// schemaCredentialSource is the schema that brought it.
const schemaCredentialSource = 90

func init() {
	if len(migrations) != schemaCredentialSource-1 {
		panic("migration 90 must follow migrations 1 to 89")
	}
	migrations = append(migrations, credentialSourceMigration)
}

// 90: four columns with a constant default, then one pass of three set-based statements over the small tables (no loop,
// no rewrite beyond the new columns). From here on "" means "not made by a built-in sign-in" for good: what an older
// server writes while a newer one runs (a rolling deploy) is simply not built-in, and its built-in person signs in again
// on a new server. Nothing is deleted. The migration runs once, as the owner of the tables, whatever the application's
// own database role is allowed to see. The tables are Scoped already: base_id leads their keys and indexes, and the
// contract steps that rebuild them (store/contract*.go) carry the new columns.
//
//	Compatibility: additive: new columns with defaults.
//	Downgrade: nothing to undo; the older server ignores the columns.
var credentialSourceMigration = migration{additive, `
ALTER TABLE sessions ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN source TEXT NOT NULL DEFAULT '';
ALTER TABLE api_tokens ADD COLUMN minted_by TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_keys ADD COLUMN source TEXT NOT NULL DEFAULT '';
` + store.SortSourceSQL("sessions", "username", "") + ` WHERE source = '';
` + store.SortSourceSQL("api_tokens", "username", "") + ` WHERE source = '';
` + store.SortSourceSQL("ssh_keys", "owner", " AND "+store.BuiltInGroupSQL("ssh_keys.groups")) + ` WHERE source = '' AND kind = 'user';
`}
