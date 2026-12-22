-- The tables of the kernel whose writers wait for a session of this database right now. A table made in a transaction that has not
-- ended is not among them: this statement, run by another session, does not see it.
SELECT DISTINCT c.relname::text
FROM pg_catalog.pg_locks l
JOIN pg_catalog.pg_class c ON c.oid = l.relation
WHERE l.granted AND l.locktype = 'relation' AND c.relnamespace = 'kernel'::regnamespace AND c.relkind IN ('r', 'p')
  AND l.database = (SELECT oid FROM pg_catalog.pg_database WHERE datname = current_database())
  AND l.mode IN ('ShareLock', 'ShareRowExclusiveLock', 'ExclusiveLock', 'AccessExclusiveLock')
ORDER BY 1;
