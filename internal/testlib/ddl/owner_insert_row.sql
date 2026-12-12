SELECT set_config('launchway.org', {{.Bind}}, true);
DO $attempt$
BEGIN
    INSERT INTO {{.Table}} SELECT (json_populate_record(NULL::{{.Table}}, json_build_object('org_id', {{.RowOrg}}::text))).*;
END
$attempt$;
