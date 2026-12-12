SELECT set_config('launchway.org', {{.Bind}}, true);
DO $attempt$
BEGIN
    INSERT INTO {{.Table}} (org_id) VALUES ({{.RowOrg}}::uuid);
END
$attempt$;
