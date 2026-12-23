-- One repository is removed and nothing else: what a build from before places does, which knows of no register.
DELETE FROM git.repositories WHERE org_id = current_setting('launchway.org')::uuid AND id = '0192a3b4-0001-7000-8000-000000000100';
