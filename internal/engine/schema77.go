package engine

// Schema 77: the inventory of Squadrons (docs/guide/projects.md). A Squadron is an application service; its owner,
// support group and business application, the components (repositories, pipelines, images) that belong to it, the
// environments each component may deploy to, and the rules that put a component under a Squadron.

// schemaInventory is the schema that brought it.
const schemaInventory = 77

func init() {
	if len(migrations) != schemaInventory-1 {
		panic("migration 77 must follow migrations 1 to 76")
	}
	migrations = append(migrations, inventoryMigration)
}

// 77: five new tables, every one of them a Base table (base_id begins every key). business_applications are the level
// above a Squadron. project_services holds the application-service facts of a Squadron (a Squadron, stored as a unit):
// owner, support group, business application, the CMDB id, the PCI scope flag. components are what is built and run;
// component_projects says which Squadrons a component belongs to (many to many; home marks the one that owns it);
// component_environments are the allowed-to-deploy rules (none for a component: no limit); assignment_rules put a
// component under a Squadron by CMDB id, topic or name pattern.
//
//	Compatibility: additive: new tables, ignored by an older server.
//	Downgrade: nothing to undo; an older server does not enforce the deploy rules.
var inventoryMigration = migration{additive, `
CREATE TABLE business_applications (
  base_id        TEXT    NOT NULL,
  name           TEXT    NOT NULL,
  display_name   TEXT    NOT NULL DEFAULT '',
  business_owner TEXT    NOT NULL DEFAULT '',
  cmdb_id        TEXT    NOT NULL DEFAULT '',
  source         TEXT    NOT NULL DEFAULT 'manual',
  updated_at     {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, name)
);
CREATE TABLE project_services (
  base_id              TEXT    NOT NULL,
  project              TEXT    NOT NULL,
  owner                TEXT    NOT NULL DEFAULT '',
  support_group        TEXT    NOT NULL DEFAULT '',
  business_application TEXT    NOT NULL DEFAULT '',
  cmdb_id              TEXT    NOT NULL DEFAULT '',
  pci_scope            INTEGER NOT NULL DEFAULT 0,
  organization         TEXT    NOT NULL DEFAULT '',
  source               TEXT    NOT NULL DEFAULT 'manual',
  updated_at           {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, project)
);
CREATE INDEX project_services_cmdb ON project_services(base_id, cmdb_id);
CREATE TABLE components (
  base_id      TEXT    NOT NULL,
  id           TEXT    NOT NULL,
  kind         TEXT    NOT NULL,
  name         TEXT    NOT NULL,
  ref          TEXT    NOT NULL,
  flight       TEXT    NOT NULL DEFAULT '',
  home_project TEXT    NOT NULL DEFAULT '',
  cmdb_id      TEXT    NOT NULL DEFAULT '',
  source       TEXT    NOT NULL DEFAULT 'builtin',
  seen_at      {{BIG}} NOT NULL DEFAULT 0,
  updated_at   {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
CREATE UNIQUE INDEX components_ref ON components(base_id, kind, ref);
CREATE INDEX components_cmdb ON components(base_id, cmdb_id);
CREATE TABLE component_projects (
  base_id      TEXT NOT NULL,
  component_id TEXT NOT NULL,
  project      TEXT NOT NULL,
  how          TEXT NOT NULL DEFAULT 'manual',
  PRIMARY KEY (base_id, component_id, project)
);
CREATE INDEX component_projects_project ON component_projects(base_id, project);
CREATE TABLE component_environments (
  base_id      TEXT NOT NULL,
  component_id TEXT NOT NULL,
  environment  TEXT NOT NULL,
  PRIMARY KEY (base_id, component_id, environment)
);
CREATE TABLE assignment_rules (
  base_id    TEXT    NOT NULL,
  id         TEXT    NOT NULL,
  kind       TEXT    NOT NULL,
  pattern    TEXT    NOT NULL,
  project    TEXT    NOT NULL,
  created_by TEXT    NOT NULL DEFAULT '',
  created_at {{BIG}} NOT NULL DEFAULT 0,
  PRIMARY KEY (base_id, id)
);
`}
