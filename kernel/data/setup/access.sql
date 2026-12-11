-- Who may use the database at all, and the limits of each login. These are rights and settings of the database itself,
-- which a copy of the database made from a template does not inherit, so run this on every database that is made, as
-- its administrator, after the logins exist. Safe to run again.
DO $setup$
BEGIN
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO {{.Owner}}, {{.App}}, {{.Read}}', current_database());
    EXECUTE format('GRANT CREATE ON DATABASE %I TO {{.Owner}}', current_database());
    -- The limits are set on the logins as well as by the pool and at the start of every transaction, so a connection
    -- that reaches the database some other way (a pooling proxy, a console) has them too.
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET statement_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET lock_timeout = ''5s''', current_database());
    EXECUTE format('ALTER ROLE {{.App}} IN DATABASE %I SET idle_in_transaction_session_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET statement_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET lock_timeout = ''5s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET idle_in_transaction_session_timeout = ''30s''', current_database());
    EXECUTE format('ALTER ROLE {{.Read}} IN DATABASE %I SET default_transaction_read_only = on', current_database());
END
$setup$;
