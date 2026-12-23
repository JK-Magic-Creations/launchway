-- No resource has a place, as an earlier build left them.
DELETE FROM kernel.resources WHERE org_id = current_setting('launchway.org')::uuid;
