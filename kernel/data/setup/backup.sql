-- The login of the backup job: it may connect, read every table, and see every row of every Organization (BYPASSRLS, which pg_dump
-- needs on tables whose policy is forced even on their owner). It is made by the administrator, as the four logins are, and holds
-- nothing else: no right to write, to create or to log in to the database as anything but a reader. Safe to run again.
DO $setup$
BEGIN
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO {{.Backup}}', current_database());
    EXECUTE format('ALTER ROLE {{.Backup}} IN DATABASE %I SET default_transaction_read_only = on', current_database());
END
$setup$;
ALTER ROLE {{.Backup}} BYPASSRLS;
-- The job uses one connection at a time; a login that reads every row is not one to open many with.
ALTER ROLE {{.Backup}} CONNECTION LIMIT 4;
GRANT pg_read_all_data TO {{.Backup}};
