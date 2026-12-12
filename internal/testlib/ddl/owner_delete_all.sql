SELECT set_config('launchway.org', {{.Bind}}, true);
DO $attempt$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM {{.Table}};
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        RAISE EXCEPTION 'removed % rows', removed USING ERRCODE = 'P0001';
    END IF;
END
$attempt$;
