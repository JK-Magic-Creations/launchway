-- The text of a definition file as a Station read it, each text once for a pipeline: who may read a pipeline sees its file wherever the
-- repository is hosted. A Flight names the text it was read from; the rows of an earlier build name none, and only the normalized
-- definition of theirs is kept.
CREATE TABLE pipelines.definition_files (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    sha256 bytea NOT NULL,
    body bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT definition_files_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT definition_files_pipeline_id_fkey FOREIGN KEY (org_id, pipeline_id) REFERENCES pipelines.pipelines (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT definition_files_sha256_check CHECK (octet_length(sha256) = 32),
    CONSTRAINT definition_files_body_check CHECK (octet_length(body) <= 1048576)
);

-- One row for each text of a pipeline; the insert-or-keep of a read and the removal of a pipeline read this index.
CREATE UNIQUE INDEX definition_files_org_id_pipeline_id_sha256_key ON pipelines.definition_files (org_id, pipeline_id, sha256);

SELECT kernel.wall('pipelines.definition_files');

COMMENT ON TABLE pipelines.definition_files IS 'class=operational; about=the definition files Stations read, each text kept once for a pipeline';
COMMENT ON COLUMN pipelines.definition_files.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.definition_files.id IS 'class=operational';
COMMENT ON COLUMN pipelines.definition_files.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.definition_files.sha256 IS 'class=operational; note=the SHA-256 of the text';
COMMENT ON COLUMN pipelines.definition_files.body IS 'class=operational; note=the text as it is in the repository: its steps and the names of its secrets, which hold their values elsewhere';
COMMENT ON COLUMN pipelines.definition_files.created_at IS 'class=operational; note=when a Station read this text first';

-- No foreign key: the texts of a pipeline are removed after its Flights, in the same walk.
ALTER TABLE pipelines.flights ADD COLUMN file_id uuid;
ALTER TABLE pipelines.flights ADD COLUMN file_read_at timestamptz;
COMMENT ON COLUMN pipelines.flights.file_id IS 'class=operational; note=the text of the definition file the Station read for the Flight, none before that and in the rows of an earlier build';
COMMENT ON COLUMN pipelines.flights.file_read_at IS 'class=operational; note=when the Station had read it. A Flight that repeats another has the time of that one';
