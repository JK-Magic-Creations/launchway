-- An installation's trail whose months have run out: every partition of it is detached, so no entry finds a month to go into, as
-- on the first day after the last partition ends.
DO $detach$
DECLARE
    child regclass;
BEGIN
    FOR child IN SELECT inhrelid::regclass FROM pg_inherits WHERE inhparent = to_regclass('kernel.cell_entries') LOOP
        EXECUTE format('ALTER TABLE kernel.cell_entries DETACH PARTITION %s', child);
    END LOOP;
END
$detach$;
