SELECT set_config('launchway.org', {{.Bind}}, true);
DO $attempt$
DECLARE
    changed bigint;
BEGIN
    UPDATE {{.Table}} SET org_id = org_id;
    GET DIAGNOSTICS changed = ROW_COUNT;
    IF changed > 0 THEN
        RAISE EXCEPTION 'changed % rows', changed USING ERRCODE = 'P0001';
    END IF;
END
$attempt$;
