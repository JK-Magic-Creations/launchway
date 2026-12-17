-- The shape of a pipeline's values, checked in the table as well as by the module: no settings are defined yet, so the settings are
-- the empty object; and a repository address holds no query, no fragment and no password, so a credential written in one is never
-- stored. The module refuses these values first, so the checks hold on every row that is written from here on. The rows an earlier
-- build wrote are checked by the file after this one.
ALTER TABLE pipelines.pipelines ADD CONSTRAINT pipelines_settings_empty_check CHECK (settings = '{}'::jsonb) NOT VALID;
ALTER TABLE pipelines.pipelines ADD CONSTRAINT pipelines_repository_url_shape_check CHECK (
    repository_url !~ '[?#]'
    AND repository_url !~ '^https://[^/]*@'
    AND repository_url !~ '^ssh://[^/]*:[^/]*@'
    AND repository_url !~ '^[^/@]*:[^/@]*@'
) NOT VALID;
