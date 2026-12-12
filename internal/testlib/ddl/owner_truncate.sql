SELECT set_config('launchway.org', {{.Bind}}, true);
TRUNCATE {{.Table}};
