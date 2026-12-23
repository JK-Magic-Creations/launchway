-- An output: a file or a directory a step hands to the steps that need it, stored as one object (a tar of its files, made on the Station). The
-- row belongs to one attempt, and goes with it. The object is removed a week after it was written, and the row then says what was there.
CREATE TABLE pipelines.outputs (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    flight_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    step text NOT NULL,
    name text NOT NULL,
    type text NOT NULL,
    path text NOT NULL,
    object_id uuid NOT NULL,
    files int4 NOT NULL,
    bytes int8 NOT NULL,
    sha256 text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT outputs_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT outputs_attempt_id_fkey FOREIGN KEY (org_id, attempt_id) REFERENCES pipelines.step_attempts (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT outputs_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT outputs_name_check CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    CONSTRAINT outputs_type_check CHECK (type IN ('file', 'directory')),
    CONSTRAINT outputs_path_check CHECK (length(path) BETWEEN 1 AND 1024),
    CONSTRAINT outputs_files_check CHECK (files >= 0),
    CONSTRAINT outputs_bytes_check CHECK (bytes >= 0),
    CONSTRAINT outputs_sha256_check CHECK (sha256 ~ '^[0-9a-f]{64}$')
);

-- An attempt hands on a name once, and its outputs are found by it.
CREATE UNIQUE INDEX outputs_org_id_attempt_id_name_key ON pipelines.outputs (org_id, attempt_id, name);
-- What the steps of a Flight handed on, for the step that needs them.
CREATE INDEX outputs_org_id_flight_id_step_idx ON pipelines.outputs (org_id, flight_id, step);

SELECT kernel.wall('pipelines.outputs');

COMMENT ON TABLE pipelines.outputs IS 'class=operational; about=the files and directories a step attempt handed to the steps that need it, each one stored object';
COMMENT ON COLUMN pipelines.outputs.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.outputs.id IS 'class=operational';
COMMENT ON COLUMN pipelines.outputs.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.outputs.attempt_id IS 'class=operational; note=the attempt that wrote the output, or that shows it for a step taken over from an earlier Flight';
COMMENT ON COLUMN pipelines.outputs.step IS 'class=operational; note=the name of the step, as the attempt names it';
COMMENT ON COLUMN pipelines.outputs.name IS 'class=operational; note=the name the definition gave the output';
COMMENT ON COLUMN pipelines.outputs.type IS 'class=operational; note=file or directory';
COMMENT ON COLUMN pipelines.outputs.path IS 'class=operational; note=where it is in the workspace, of the step that wrote it and of each that needs it';
COMMENT ON COLUMN pipelines.outputs.object_id IS 'class=operational; note=the stored object that holds the files';
COMMENT ON COLUMN pipelines.outputs.files IS 'class=operational; note=how many files and links the output holds, as the Station counted them';
COMMENT ON COLUMN pipelines.outputs.bytes IS 'class=operational; note=how many bytes the stored object holds, as the blob part counted them';
COMMENT ON COLUMN pipelines.outputs.sha256 IS 'class=operational; note=the SHA-256 of the stored object, which the Station that fetches it checks';
COMMENT ON COLUMN pipelines.outputs.created_at IS 'class=operational';
