package engine

// Schema 76: dashboards. The widgets a person arranges on Home, and the default arrangement of each role, as one small
// JSON document each (see docs/guide/home-page.md).

// schemaDashboards is the schema that brought it.
const schemaDashboards = 76

func init() {
	if len(migrations) != schemaDashboards-1 {
		panic("migration 76 must follow migrations 1 to 75")
	}
	migrations = append(migrations, dashboardsMigration)
}

// 76: dashboard_layouts holds one document for each person (kind user, owner the user name) and one for each role an
// administrator has changed (kind role, owner the role); a role without a row has the built-in default. The document
// is checked against the widget catalog before it is stored.
//
//	Compatibility: additive: one new table, ignored by an older server (whose Home page keeps its own layout).
//	Downgrade: nothing to undo; the rows wait for a newer server.
var dashboardsMigration = migration{additive, `
CREATE TABLE dashboard_layouts (
  base_id    TEXT    NOT NULL,
  kind       TEXT    NOT NULL,
  owner      TEXT    NOT NULL,
  layout     TEXT    NOT NULL,
  updated_at {{BIG}} NOT NULL DEFAULT 0,
  updated_by TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (base_id, kind, owner)
);
`}
