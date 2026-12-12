-- A ledger whose months have run out: every partition of the ledger of the Organizations is detached, so no insert finds a month
-- to go into, as on the first day after the last partition ends. The installation's trail keeps its months, so Organizations can
-- still be made.
DO $detach$
DECLARE
    parent text;
    child regclass;
BEGIN
    FOREACH parent IN ARRAY ARRAY['kernel.record_entries', 'kernel.record_private'] LOOP
        FOR child IN SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = to_regclass(parent) LOOP
            EXECUTE format('ALTER TABLE %s DETACH PARTITION %s', parent, child);
        END LOOP;
    END LOOP;
END
$detach$;
