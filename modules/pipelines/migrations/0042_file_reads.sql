-- Reads of a definition file that somebody asked for without starting a Flight. A Station of the pipeline's pool does each one as it reads the
-- definition of a Flight; the text is one of the pipeline's definition files.
CREATE TABLE pipelines.file_reads (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    ref text NOT NULL,
    source text NOT NULL,
    asked_by_kind text NOT NULL,
    asked_by uuid NOT NULL,
    status text NOT NULL DEFAULT 'waiting',
    item_id uuid,
    code text,
    problem text,
    revision text,
    ref_kind text,
    file_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    ended_at timestamptz,
    CONSTRAINT file_reads_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT file_reads_pipeline_id_fkey FOREIGN KEY (org_id, pipeline_id) REFERENCES pipelines.pipelines (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT file_reads_status_check CHECK (status IN ('waiting', 'read', 'failed')),
    CONSTRAINT file_reads_asked_by_kind_check CHECK (asked_by_kind IN ('person', 'service', 'agent', 'system', 'operator')),
    CONSTRAINT file_reads_ended_check CHECK ((status = 'waiting') = (ended_at IS NULL)),
    CONSTRAINT file_reads_ref_kind_check CHECK (ref_kind IS NULL OR ref_kind IN ('branch', 'tag', 'commit')),
    CONSTRAINT file_reads_read_check CHECK ((status = 'read') = (file_id IS NOT NULL AND revision IS NOT NULL AND ref_kind IS NOT NULL)),
    CONSTRAINT file_reads_failed_check CHECK ((status = 'failed') = (code IS NOT NULL AND problem IS NOT NULL)),
    CONSTRAINT file_reads_ref_check CHECK (octet_length(ref) BETWEEN 1 AND 255),
    CONSTRAINT file_reads_problem_check CHECK (octet_length(problem) <= 2000)
);

-- One read of a ref of a pipeline waits at a time: whoever asks again is given the one that waits.
CREATE UNIQUE INDEX file_reads_waiting_key ON pipelines.file_reads (org_id, pipeline_id, ref) WHERE status = 'waiting';
-- The newest reads of a pipeline, by the time in their ids.
CREATE INDEX file_reads_org_id_pipeline_id_id_idx ON pipelines.file_reads (org_id, pipeline_id, id);

SELECT kernel.wall('pipelines.file_reads');

COMMENT ON TABLE pipelines.file_reads IS 'class=operational; about=the reads of a definition file that were asked for without a Flight, the newest of each pipeline';
COMMENT ON COLUMN pipelines.file_reads.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.file_reads.id IS 'class=operational';
COMMENT ON COLUMN pipelines.file_reads.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.file_reads.ref IS 'class=operational; note=the branch, tag or commit to read the file at';
COMMENT ON COLUMN pipelines.file_reads.source IS 'class=operational; note=where the file is read from, as in read_source of a Flight';
COMMENT ON COLUMN pipelines.file_reads.asked_by_kind IS 'class=operational; note=the kind of the principal that asked';
COMMENT ON COLUMN pipelines.file_reads.asked_by IS 'class=operational; note=the id of the principal that asked, of whose reads only some may wait at once';
COMMENT ON COLUMN pipelines.file_reads.status IS 'class=operational';
COMMENT ON COLUMN pipelines.file_reads.item_id IS 'class=operational; note=the work a Station of the pool takes';
COMMENT ON COLUMN pipelines.file_reads.code IS 'class=operational; note=why the file could not be read';
COMMENT ON COLUMN pipelines.file_reads.problem IS 'class=operational; note=the same in words';
COMMENT ON COLUMN pipelines.file_reads.revision IS 'class=operational; note=the commit the file was read at';
COMMENT ON COLUMN pipelines.file_reads.ref_kind IS 'class=operational';
COMMENT ON COLUMN pipelines.file_reads.file_id IS 'class=operational; note=the text that was read';
COMMENT ON COLUMN pipelines.file_reads.created_at IS 'class=operational; note=when it was asked for';
COMMENT ON COLUMN pipelines.file_reads.ended_at IS 'class=operational; note=when a Station had read it, or it was given up';
