-- The rights on one schema, run by the migration runner as the owner login after every migration of the source that
-- owns the schema. The rule is fixed, and no migration writes a GRANT of its own: the application login reads and writes
-- rows (never TRUNCATE, never TRIGGER, never REFERENCES) and the read login reads.
GRANT USAGE ON SCHEMA {{.Schema}} TO {{.App}}, {{.Read}};
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA {{.Schema}} TO {{.App}};
GRANT SELECT ON ALL TABLES IN SCHEMA {{.Schema}} TO {{.Read}};
GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA {{.Schema}} TO {{.App}};
GRANT SELECT ON ALL SEQUENCES IN SCHEMA {{.Schema}} TO {{.Read}};
{{if eq .Schema "kernel"}}-- The ledger is written by the owner login only.
REVOKE INSERT, UPDATE, DELETE ON kernel.schema_migrations FROM {{.App}};
{{end}}