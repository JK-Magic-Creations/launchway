-- A trigger of its own on a table behind the wall that says the transaction recorded an entry whenever the table is written. The
-- end check of units refuses to start on a database that has one.
CREATE TABLE recordforged.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('recordforged.things');
CREATE FUNCTION recordforged.recorded() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM set_config('launchway.unit_recorded', 'on', true);
    RETURN NULL;
END
$f$;
CREATE TRIGGER recorded AFTER INSERT ON recordforged.things FOR EACH STATEMENT EXECUTE FUNCTION recordforged.recorded();
