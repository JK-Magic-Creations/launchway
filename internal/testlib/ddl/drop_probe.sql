DO $drop$
DECLARE r text;
BEGIN
    FOR r IN SELECT rolname FROM pg_roles WHERE rolname LIKE 'lwt\_%\_SUFFIX' LOOP
        EXECUTE format('DROP OWNED BY %I', r);
    END LOOP;
    FOR r IN SELECT rolname FROM pg_roles WHERE rolname LIKE 'lwt\_%\_SUFFIX' LOOP
        EXECUTE format('DROP ROLE %I', r);
    END LOOP;
END
$drop$;
