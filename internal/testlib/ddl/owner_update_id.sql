SELECT set_config('launchway.org', {{.Bind}}, true);
UPDATE {{.Table}} SET id = id;
