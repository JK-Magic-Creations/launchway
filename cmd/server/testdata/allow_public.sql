-- The Organization allows public resources, as its Project settings would say it.
INSERT INTO kernel.project_settings (org_id, id, max_depth, allow_public)
VALUES (current_setting('launchway.org')::uuid, gen_random_uuid(), 8, true);
