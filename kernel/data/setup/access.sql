-- Who may use the database at all: nobody but the three logins, and of them only the owner creates schemas. These are
-- rights of the database itself, which a copy of the database made from a template does not inherit, so run this on
-- every database that is made, as its administrator, after the logins exist. Safe to run again.
-- Nobody else may use the database, and the logins have no right beyond what is granted here.
DO $setup$
BEGIN
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO lw_owner, lw_app, lw_read', current_database());
    EXECUTE format('GRANT CREATE ON DATABASE %I TO lw_owner', current_database());
END
$setup$;

