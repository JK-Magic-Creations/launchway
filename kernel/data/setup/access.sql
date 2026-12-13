-- Who may use the database at all, and the limits of each login. These are rights and settings of the database itself,
-- which a copy of the database made from a template does not inherit, so run this on every database that is made, as
-- its administrator, after the logins exist. Safe to run again.
DO $setup$
BEGIN
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO {{.Owner}}, {{.App}}, {{.Read}}, {{.Erase}}', current_database());
    EXECUTE format('GRANT CREATE ON DATABASE %I TO {{.Owner}}', current_database());
    -- The limits are set on the logins as well as by the pool and at the start of every transaction, so a connection
    -- that reaches the database some other way (a pooling proxy, a console) has them too.
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET statement_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET lock_timeout = ''5s''', current_database());
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET idle_in_transaction_session_timeout = ''30s''', current_database());
    -- The longest transaction of the logins the server connects as: the application inserts entries of the ledger, the erase login
    -- deletes them, the read login reads them. An entry is stamped with the start of its transaction, so a reader knows from this
    -- when no earlier entry can still appear; a pool does not open on a login without it.
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET transaction_timeout = ''{{.LongestTransaction}}''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET statement_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET lock_timeout = ''5s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET idle_in_transaction_session_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET transaction_timeout = ''{{.LongestTransaction}}''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET default_transaction_read_only = on', current_database());
    EXECUTE format('ALTER ROLE {{.Erase}} IN DATABASE %I SET statement_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Erase}} IN DATABASE %I SET lock_timeout = ''5s''', current_database());
    EXECUTE format('ALTER ROLE {{.Erase}} IN DATABASE %I SET idle_in_transaction_session_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Erase}} IN DATABASE %I SET transaction_timeout = ''{{.LongestTransaction}}''', current_database());
END
$setup$;
-- Large objects live outside the tables, so no row-level policy covers them. No login of the data layer uses them, so
-- the functions that create, read, write or remove one are taken away from everyone (the administrator keeps them).
DO $setup$
DECLARE fn regprocedure;
BEGIN
    FOR fn IN
        SELECT p.oid::regprocedure FROM pg_catalog.pg_proc p
        WHERE p.pronamespace = 'pg_catalog'::regnamespace AND p.proname ~ '^(lo_[a-z0-9_]+|lo(read|write)|lo_open)$'
    LOOP
        EXECUTE format('REVOKE EXECUTE ON FUNCTION %s FROM PUBLIC', fn);
    END LOOP;
END
$setup$;
