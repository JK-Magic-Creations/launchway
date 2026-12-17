-- The checks of 0002 are proven on every row: the rows an earlier build wrote hold to the same shape the module now enforces.
ALTER TABLE pipelines.pipelines VALIDATE CONSTRAINT pipelines_settings_empty_check;
ALTER TABLE pipelines.pipelines VALIDATE CONSTRAINT pipelines_repository_url_shape_check;
