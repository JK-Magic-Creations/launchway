package engine

// Schema 82: risk, types and Clearance for change records (docs/guide/changes.md). A change gets a score, a type, who must
// clear it and, for an emergency, its reason and its review. The Organization's change policy, the standard changes read
// from Git and the Clearances given are kept in tables of their own.

// schemaChangeClearance is the schema that brought it.
const schemaChangeClearance = 82

func init() {
	if len(migrations) != schemaChangeClearance-1 {
		panic("migration 82 must follow migrations 1 to 81")
	}
	migrations = append(migrations, changeClearanceMigration)
}

// 82: changes gets the reason of an emergency, who declared it, its review, the standard change that matched and how many Clearances it
// needs; risk_policies holds an Organization's change policy as JSON (its risk rules, thresholds and who clears); change_templates
// holds the standard changes last read from Git; change_approvals holds each Clearance given or refused, one per person.
//
//	Compatibility: additive: new columns with defaults and new tables, ignored by an older server.
//	Downgrade: nothing to undo; an older server ignores the new columns and tables, and users.email_verified, which says whether
//	the identity provider vouched for a person's address (0 until they next sign in).
var changeClearanceMigration = migration{additive, `
ALTER TABLE changes ADD COLUMN emergency_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE changes ADD COLUMN emergency_by TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN email_verified INTEGER NOT NULL DEFAULT 0;
ALTER TABLE changes ADD COLUMN reviewed_by TEXT NOT NULL DEFAULT '';
ALTER TABLE changes ADD COLUMN reviewed_at {{BIG}} NOT NULL DEFAULT 0;
ALTER TABLE changes ADD COLUMN review_note TEXT NOT NULL DEFAULT '';
ALTER TABLE changes ADD COLUMN template TEXT NOT NULL DEFAULT '';
ALTER TABLE changes ADD COLUMN needed INTEGER NOT NULL DEFAULT 0;

CREATE TABLE risk_policies (
  base_id    TEXT    NOT NULL,
  policy     TEXT    NOT NULL DEFAULT '',
  updated_at {{BIG}} NOT NULL DEFAULT 0,
  updated_by TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id)
);

CREATE TABLE change_templates (
  base_id      TEXT    NOT NULL,
  name         TEXT    NOT NULL,
  condition    TEXT    NOT NULL,
  repositories TEXT    NOT NULL DEFAULT '',
  description  TEXT    NOT NULL DEFAULT '',
  source       TEXT    NOT NULL DEFAULT '',
  version      TEXT    NOT NULL DEFAULT '',
  loaded_at    {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, name)
);

CREATE TABLE change_approvals (
  base_id   TEXT    NOT NULL,
  change_id TEXT    NOT NULL,
  actor     TEXT    NOT NULL,
  decision  TEXT    NOT NULL,
  stage     TEXT    NOT NULL DEFAULT 'clearance',
  comment   TEXT    NOT NULL DEFAULT '',
  at        {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, change_id, actor)
);
`}
