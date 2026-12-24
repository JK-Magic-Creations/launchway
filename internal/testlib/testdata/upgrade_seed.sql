INSERT INTO kernel.organizations (id, slug, home_cell)
VALUES (current_setting('launchway.org')::uuid, 'seeded', 'here');
