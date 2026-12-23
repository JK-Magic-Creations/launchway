-- Since when a pipeline allows what it allows, by the clock of the database: what ran before a person allowed it is not what that person looked
-- at, and is not given secrets by being run again.
--
-- secret_refs_since says it for each pattern of secret_refs, and source_set_at for where the pipeline reads from (its address, the repository it
-- is linked to, its file). A pattern without a time was there before this file, or was named by a server of the build before: it is allowed as
-- it is now. The same holds for a pipeline without source_set_at.
ALTER TABLE pipelines.pipelines ADD COLUMN secret_refs_since jsonb;
ALTER TABLE pipelines.pipelines ADD COLUMN source_set_at timestamptz;

COMMENT ON COLUMN pipelines.pipelines.secret_refs_since IS 'class=operational; note=for each pattern of secret_refs that was named after the pipeline was made, when it was';
COMMENT ON COLUMN pipelines.pipelines.source_set_at IS 'class=operational; note=when the address, the linked repository or the file of the pipeline last changed, empty when none has';
