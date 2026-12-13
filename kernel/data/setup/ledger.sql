-- The rights only the kernel's own schema has, run by the migration runner after the grants on that schema. The ledger is
-- written by the owner login only.
REVOKE INSERT, UPDATE, DELETE ON kernel.schema_migrations FROM {{.App}};
-- The functions the application executes, all of them the kernel's own: the door for writers, and the deletion sweep's
-- batch. Both run with the caller's rights (the wall applies to them) and are listed in the login check (pinnedFunctions).
-- They are made by later migrations than the first, so each is granted once it exists.
DO $grant$
BEGIN
    IF to_regprocedure('kernel.bind_for_write(text, uuid)') IS NOT NULL THEN
        GRANT EXECUTE ON FUNCTION kernel.bind_for_write(text, uuid) TO {{.App}};
    END IF;
    IF to_regprocedure('kernel.sweep_batch(text, text, integer)') IS NOT NULL THEN
        GRANT EXECUTE ON FUNCTION kernel.sweep_batch(text, text, integer) TO {{.App}}, {{.Erase}};
    END IF;
END
$grant$;
-- The erase login reaches the kernel's schema and nothing of it but what follows: the columns of the table of Organizations that
-- binding a transaction reads (row-level security shows it the bound Organization alone), the sweep's one statement (above) and
-- the tables of the ledger (below). Its right on the table of Organizations is set column by column, so a column added later is
-- not readable by it.
GRANT USAGE ON SCHEMA kernel TO {{.Erase}};
DO $erase$
BEGIN
    IF to_regclass('kernel.organizations') IS NOT NULL THEN
        REVOKE ALL ON kernel.organizations FROM {{.Erase}};
        GRANT SELECT (id, state, home_cell) ON kernel.organizations TO {{.Erase}};
    END IF;
END
$erase$;
-- The tables that only ever grow (the pinned list of the setup package, AppendOnly): the ledger of the Organizations, the sealed
-- side of its entries and the installation's own trail. The application and the read login may read them and the application
-- may insert; nobody may change a row or empty a table, the owner login included (it can still drop a whole partition, which
-- is a change of shape, not a delete). Only the erase login may delete, and only from the tables the list marks erased (the
-- ledger of the Organizations), which it may also read and nothing more: the sweep of an Organization that is being deleted
-- removes its rows there, row-level security holds it to that one Organization, and a trigger on each table refuses a delete
-- unless the Organization is being deleted (kernel.ledger_erasable). Nobody may delete from the installation's trail, which
-- keeps the record that the Organization was erased.
-- The application inserts naming every column but txn_at, which only the database sets (to the start of the writing
-- transaction): an insert that names it is refused. Each table and every one of its partitions is named by walking the
-- partition tree, so a partition made later is held the same way the day it is made: this script runs after every migration.
-- The tables are made by later migrations than the first, so each is held once it exists.
DO $append_only$
DECLARE
    parent text;
    child regclass;
    insertable text;
BEGIN
    FOREACH parent IN ARRAY {{.AppendOnly}} LOOP
        IF to_regclass(parent) IS NOT NULL THEN
            FOR child IN SELECT relid FROM pg_partition_tree(to_regclass(parent)) LOOP
                SELECT string_agg(quote_ident(a.attname), ', ' ORDER BY a.attnum) INTO insertable
                FROM pg_attribute a WHERE a.attrelid = child AND a.attnum > 0 AND NOT a.attisdropped AND a.attname <> 'txn_at';
                EXECUTE format('REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON %s FROM {{.App}}, {{.Read}}', child);
                EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE ON %s FROM {{.Owner}}', child);
                EXECUTE format('REVOKE ALL ON %s FROM {{.Erase}}', child);
                IF parent = ANY({{.Erased}}) THEN
                    EXECUTE format('GRANT SELECT, DELETE ON %s TO {{.Erase}}', child);
                END IF;
                EXECUTE format('GRANT INSERT (%s) ON %s TO {{.App}}', insertable, child);
            END LOOP;
        END IF;
    END LOOP;
END
$append_only$;
