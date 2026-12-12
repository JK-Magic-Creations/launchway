SELECT set_config('launchway.org', {{.Bind}}, true);
DO $attempt$
BEGIN
    UPDATE {{.Table}} SET org_id = {{.RowOrg}}::uuid;
END
$attempt$;
