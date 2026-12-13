-- The function of the check at commit made to look up its calls in another schema first, where a function of the same name as
-- the server's reads no setting: its body is the kernel's, so only its settings show it. The end check of units refuses to start
-- on a database that has one.
CREATE TABLE searchpath.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('searchpath.things');
CREATE FUNCTION searchpath.current_setting(name text, missing_ok boolean) RETURNS text LANGUAGE sql AS $f$ SELECT ''::text $f$;
ALTER FUNCTION kernel.unit_commit() SET search_path = searchpath, pg_catalog;
