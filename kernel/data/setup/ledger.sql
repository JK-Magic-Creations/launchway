-- The ledger is written by the owner login only. The migration runner runs this after the grants of the kernel's own schema.
REVOKE INSERT, UPDATE, DELETE ON kernel.schema_migrations FROM {{.App}};
