-- What a step attempt keeps of the bytes it made: how long its log is, and whether the Station ended it (a log the Station could not end is
-- kept as far as it went, and says so), and how many artifacts it kept. The log's object is log_object_id, which the table had from the
-- start. The three columns are empty or zero until the attempt's result is accepted; a log of a running attempt is read from the object the
-- Station is writing, which the kernel finds by the attempt's queue item.
ALTER TABLE pipelines.step_attempts ADD COLUMN log_bytes int8;
ALTER TABLE pipelines.step_attempts ADD COLUMN log_complete bool;
ALTER TABLE pipelines.step_attempts ADD COLUMN artifact_count int4 NOT NULL DEFAULT 0;

COMMENT ON COLUMN pipelines.step_attempts.log_bytes IS 'class=operational; note=how many bytes the log of the attempt holds, set when its result is accepted';
COMMENT ON COLUMN pipelines.step_attempts.log_complete IS 'class=operational; note=true when the Station ended the log, false when it did not and the log is kept as far as it went';
COMMENT ON COLUMN pipelines.step_attempts.artifact_count IS 'class=operational; note=how many named artifacts the attempt kept';

-- An artifact: one named set of files a step kept, stored as one object (a tar of the files, made on the Station) with the list of the files
-- in it. The manifest names each file by its path in the workspace, its size, the SHA-256 of its content and its mode; it is a list of at
-- most the limit of files and at most a mebibyte of text. The row belongs to one attempt, and goes with it.
CREATE TABLE pipelines.artifacts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    flight_id uuid NOT NULL,
    attempt_id uuid NOT NULL,
    step text NOT NULL,
    attempt int4 NOT NULL,
    name text NOT NULL,
    object_id uuid NOT NULL,
    files int4 NOT NULL,
    bytes int8 NOT NULL,
    manifest jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT artifacts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT artifacts_attempt_id_fkey FOREIGN KEY (org_id, attempt_id) REFERENCES pipelines.step_attempts (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT artifacts_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT artifacts_attempt_check CHECK (attempt > 0),
    CONSTRAINT artifacts_name_check CHECK (name ~ '^[a-z0-9][a-z0-9._-]{0,62}$'),
    CONSTRAINT artifacts_files_check CHECK (files >= 0),
    CONSTRAINT artifacts_bytes_check CHECK (bytes >= 0),
    CONSTRAINT artifacts_manifest_check CHECK (jsonb_typeof(manifest) = 'array' AND octet_length(manifest::text) <= 1048576)
);

-- An attempt keeps a name once, and the artifacts of a Flight are listed by step, attempt and name through this index.
CREATE UNIQUE INDEX artifacts_org_id_flight_id_step_attempt_name_key ON pipelines.artifacts (org_id, flight_id, step, attempt, name);
-- The attempt of an artifact, for the foreign key.
CREATE INDEX artifacts_org_id_attempt_id_idx ON pipelines.artifacts (org_id, attempt_id);

SELECT kernel.wall('pipelines.artifacts');

COMMENT ON TABLE pipelines.artifacts IS 'class=operational; about=the named sets of files a step attempt kept, each one stored object with the list of its files';
COMMENT ON COLUMN pipelines.artifacts.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.artifacts.id IS 'class=operational';
COMMENT ON COLUMN pipelines.artifacts.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.artifacts.attempt_id IS 'class=operational; note=the attempt that kept the artifact';
COMMENT ON COLUMN pipelines.artifacts.step IS 'class=operational; note=the name of the step, as the attempt names it';
COMMENT ON COLUMN pipelines.artifacts.attempt IS 'class=operational; note=the number of the attempt';
COMMENT ON COLUMN pipelines.artifacts.name IS 'class=operational; note=the name the definition gave the set of files';
COMMENT ON COLUMN pipelines.artifacts.object_id IS 'class=operational; note=the stored object that holds the files';
COMMENT ON COLUMN pipelines.artifacts.files IS 'class=operational; note=how many files the artifact holds';
COMMENT ON COLUMN pipelines.artifacts.bytes IS 'class=operational; note=how many bytes the stored object holds, as the blob part counted them';
COMMENT ON COLUMN pipelines.artifacts.manifest IS 'class=operational; note=the paths, sizes, SHA-256 and modes of the files, as the Station listed them';
COMMENT ON COLUMN pipelines.artifacts.created_at IS 'class=operational';
