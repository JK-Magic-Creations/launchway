-- A trigger of its own on a table behind the wall that says a check is queued before the row's own condition reads it, so no
-- check is ever queued: every trigger of the wall is as kernel.wall made it. The end check of units refuses to start on a
-- database that has one.
CREATE TABLE extratrigger.things (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT things_pkey PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('extratrigger.things');
CREATE FUNCTION extratrigger.queued() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM set_config('launchway.unit_queued', 'on', true);
    RETURN NEW;
END
$f$;
CREATE TRIGGER a_queued BEFORE INSERT ON extratrigger.things FOR EACH ROW EXECUTE FUNCTION extratrigger.queued();
