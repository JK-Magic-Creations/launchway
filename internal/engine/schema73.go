package engine

// Schema 73: event sources fed by adapters (docs/guide/event-sources.md): a source may be fed by a message queue, a
// stream, a bucket or a calendar instead of a call to its address.

// schemaSourceAdapters is the schema that brought the adapter columns and event_source_health.
const schemaSourceAdapters = 73

func init() {
	if len(migrations) != schemaSourceAdapters-1 {
		panic("migration 73 must follow migrations 1 to 72")
	}
	migrations = append(migrations, sourceAdaptersMigration)
}

// 73: event_sources gains kind ('webhook', the call to its address that every source was until now, or the name of an
//
//	adapter), config (the adapter's settings as JSON, with no credential in it) and config_sealed (the adapter's
//	credentials as JSON under the root key, bound to the row). event_source_health holds what each source's adapter
//	last reported, so that every server and page reads the same: its state, the last error, the last message and
//	the counts since it started.
//	Compatibility: additive: columns with defaults and a new table, ignored by an older server (which treats every
//	  source as a webhook and would refuse a call to an adapter's source, which has no secret).
//	Downgrade: nothing to undo.
var sourceAdaptersMigration = migration{additive, `
ALTER TABLE event_sources ADD COLUMN kind TEXT NOT NULL DEFAULT 'webhook';
ALTER TABLE event_sources ADD COLUMN config TEXT NOT NULL DEFAULT '';
ALTER TABLE event_sources ADD COLUMN config_sealed TEXT NOT NULL DEFAULT '';
CREATE TABLE event_source_health (
  source_id    TEXT    PRIMARY KEY,
  state        TEXT    NOT NULL DEFAULT '',
  last_error   TEXT    NOT NULL DEFAULT '',
  last_message {{BIG}} NOT NULL DEFAULT 0,
  received     INTEGER NOT NULL DEFAULT 0,
  delivered    INTEGER NOT NULL DEFAULT 0,
  duplicates   INTEGER NOT NULL DEFAULT 0,
  failed       INTEGER NOT NULL DEFAULT 0,
  updated_at   {{BIG}} NOT NULL DEFAULT 0
);
`}
