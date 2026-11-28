package engine

// Schema 72: the webhooks Launchway makes on outside Git hosts (docs/guide/outside-host-webhooks.md).

// schemaOutsideHooks is the schema that brought outside_hooks.
const schemaOutsideHooks = 72

func init() {
	if len(migrations) != schemaOutsideHooks-1 {
		panic("migration 72 must follow migrations 1 to 71")
	}
	migrations = append(migrations, outsideHooksMigration)
}

// 72: outside_hooks, one row per repository of a connection that Launchway tried to keep a webhook on. state is
//
//	active (a signed delivery has arrived), waiting (made, no delivery yet), polling (not made: reason says why;
//	the Flight is polled instead) or orphan (the Flight is gone and the host still has the hook: removal is retried).
//	host_hook_id and host_extra name the hook on the host; secret_sealed is its signing secret under the root key,
//	bound to the row (internal/sealing); verified_at is the first signed delivery, rekeyed_at the last change of the
//	secret, checked_at the last time the hook was looked after, and fails counts the failures since.
//	Compatibility: additive: a new table, ignored by an older server (which keeps polling).
//	Downgrade: nothing to undo; the hooks on the hosts stay until removed there, and their deliveries are refused.
var outsideHooksMigration = migration{additive, `
CREATE TABLE outside_hooks (
  id            TEXT    PRIMARY KEY,
  connection_id TEXT    NOT NULL,
  repo_path     TEXT    NOT NULL,
  state         TEXT    NOT NULL,
  reason        TEXT    NOT NULL DEFAULT '',
  host_hook_id  TEXT    NOT NULL DEFAULT '',
  host_extra    TEXT    NOT NULL DEFAULT '',
  secret_sealed TEXT    NOT NULL DEFAULT '',
  events        TEXT    NOT NULL DEFAULT '',
  fails         INTEGER NOT NULL DEFAULT 0,
  created_at    {{BIG}} NOT NULL DEFAULT 0,
  verified_at   {{BIG}} NOT NULL DEFAULT 0,
  rekeyed_at    {{BIG}} NOT NULL DEFAULT 0,
  checked_at    {{BIG}} NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX outside_hooks_repo ON outside_hooks(connection_id, repo_path);
`}
