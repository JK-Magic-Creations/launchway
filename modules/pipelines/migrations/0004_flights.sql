-- The Flights of a pipeline: one run of a pipeline at a ref, and the steps it runs. A pipeline names the pool of Stations that run its
-- Flights; the pool is optional while the pipeline is made and required to start a Flight, so a pipeline made before pools were
-- named stays as it is. The pool is an id the kernel's queue holds: this module never reads the kernel's tables.
ALTER TABLE pipelines.pipelines ADD COLUMN pool_id uuid;

COMMENT ON COLUMN pipelines.pipelines.pool_id IS 'class=operational; note=the pool of Stations that run the Flights of the pipeline, empty until one is named';

-- The definitions a Flight was planned from, kept once for each Organization by the SHA-256 of the canonical JSON: two Flights of one
-- definition share one row, which a Flight names by its id. The body is the planner's canonical form of what a Station read from the repository at the Flight's
-- commit; it names secrets by reference and holds no value.
CREATE TABLE pipelines.definitions (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    sha256 bytea NOT NULL,
    body jsonb NOT NULL,
    schema_version int4 NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT definitions_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT definitions_sha256_check CHECK (octet_length(sha256) = 32),
    CONSTRAINT definitions_body_check CHECK (jsonb_typeof(body) = 'object'),
    CONSTRAINT definitions_schema_version_check CHECK (schema_version > 0)
);

-- One row for each definition of an Organization; the planner's insert-or-keep reads this index.
CREATE UNIQUE INDEX definitions_org_id_sha256_key ON pipelines.definitions (org_id, sha256);

SELECT kernel.wall('pipelines.definitions');

COMMENT ON TABLE pipelines.definitions IS 'class=operational; about=the definitions Flights were planned from, each kept once';
COMMENT ON COLUMN pipelines.definitions.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.definitions.id IS 'class=operational';
COMMENT ON COLUMN pipelines.definitions.sha256 IS 'class=operational; note=the SHA-256 of the canonical JSON of the definition';
COMMENT ON COLUMN pipelines.definitions.body IS 'class=operational; note=the canonical JSON of the definition: its steps and the references to its secrets, never a value';
COMMENT ON COLUMN pipelines.definitions.schema_version IS 'class=operational; note=the version of the canonical form';
COMMENT ON COLUMN pipelines.definitions.created_at IS 'class=operational';

-- The next Flight number of each pipeline: one row for each pipeline that has started a Flight. A start takes its number on this row, in
-- the transaction that makes the Flight, so two starts at once of one pipeline take two numbers and the second waits for the first.
CREATE TABLE pipelines.flight_counters (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    next_number int8 NOT NULL,
    CONSTRAINT flight_counters_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT flight_counters_pipeline_id_fkey FOREIGN KEY (org_id, pipeline_id) REFERENCES pipelines.pipelines (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT flight_counters_next_number_check CHECK (next_number > 1)
);

CREATE UNIQUE INDEX flight_counters_org_id_pipeline_id_key ON pipelines.flight_counters (org_id, pipeline_id);

SELECT kernel.wall('pipelines.flight_counters');

COMMENT ON TABLE pipelines.flight_counters IS 'class=operational; about=the number the next Flight of each pipeline takes';
COMMENT ON COLUMN pipelines.flight_counters.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_counters.id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_counters.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_counters.next_number IS 'class=operational; note=the number of the next Flight, one more than the last one taken';

-- A Flight: one run of a pipeline at a ref. Its status is one of five and moves only as flight.Move allows. A Flight that waits says why
-- in wait_reason (a code, with a sentence in the API). The commit and the definition are known once a Station has read the definition at
-- the ref. The Flight is started by a person, a service account or an agent, never by a Station. The version counts every change of the
-- row, for compare-and-swap. A Flight is removed with its pipeline when the pipeline is removed for good.
CREATE TABLE pipelines.flights (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pipeline_id uuid NOT NULL,
    number int8 NOT NULL,
    status text NOT NULL DEFAULT 'queued',
    wait_reason text,
    ref text NOT NULL,
    revision text,
    definition_id uuid,
    started_by_kind text NOT NULL,
    started_by uuid NOT NULL,
    is_cancel_requested bool NOT NULL DEFAULT false,
    cancel_reason text,
    deadline_at timestamptz NOT NULL,
    version int8 NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    CONSTRAINT flights_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT flights_pipeline_id_fkey FOREIGN KEY (org_id, pipeline_id) REFERENCES pipelines.pipelines (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT flights_definition_id_fkey FOREIGN KEY (org_id, definition_id) REFERENCES pipelines.definitions (org_id, id),
    CONSTRAINT flights_number_check CHECK (number > 0),
    CONSTRAINT flights_status_check CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'canceled')),
    CONSTRAINT flights_wait_reason_check CHECK (wait_reason IS NULL OR length(wait_reason) BETWEEN 1 AND 40),
    CONSTRAINT flights_ref_check CHECK (octet_length(ref) BETWEEN 1 AND 256),
    CONSTRAINT flights_revision_check CHECK (revision IS NULL OR length(revision) IN (40, 64)),
    CONSTRAINT flights_started_by_kind_check CHECK (started_by_kind IN ('person', 'service', 'agent', 'system', 'operator')),
    CONSTRAINT flights_cancel_reason_check CHECK (cancel_reason IS NULL OR length(cancel_reason) BETWEEN 1 AND 200),
    CONSTRAINT flights_version_check CHECK (version > 0),
    CONSTRAINT flights_finished_check CHECK ((status IN ('succeeded', 'failed', 'canceled')) = (finished_at IS NOT NULL))
);

-- The numbers of a pipeline are unique, and the list of a pipeline's Flights, newest first, reads this index backwards.
CREATE UNIQUE INDEX flights_org_id_pipeline_id_number_key ON pipelines.flights (org_id, pipeline_id, number);
-- The Flights of a pipeline that are not final: the limit of open Flights and the refusal of a purge read it.
CREATE INDEX flights_org_id_pipeline_id_open_idx ON pipelines.flights (org_id, pipeline_id) WHERE status IN ('queued', 'running');
-- The definition of a Flight, for the foreign key.
CREATE INDEX flights_org_id_definition_id_idx ON pipelines.flights (org_id, definition_id);

SELECT kernel.wall('pipelines.flights');

COMMENT ON TABLE pipelines.flights IS 'class=operational; about=the Flights of a pipeline: one run at a ref, its status and why it waits';
COMMENT ON COLUMN pipelines.flights.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flights.id IS 'class=operational';
COMMENT ON COLUMN pipelines.flights.pipeline_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flights.number IS 'class=operational; note=the number of the Flight among those of its pipeline, from one, never reused';
COMMENT ON COLUMN pipelines.flights.status IS 'class=operational; note=queued, running, succeeded, failed or canceled';
COMMENT ON COLUMN pipelines.flights.wait_reason IS 'class=operational; note=a code that says why a queued Flight waits';
COMMENT ON COLUMN pipelines.flights.ref IS 'class=operational; note=the branch, tag or commit the Flight was asked to run at, as given';
COMMENT ON COLUMN pipelines.flights.revision IS 'class=operational; note=the commit the ref named when a Station read the definition';
COMMENT ON COLUMN pipelines.flights.definition_id IS 'class=operational; note=the definition the Flight was planned from';
COMMENT ON COLUMN pipelines.flights.started_by_kind IS 'class=operational; note=the kind of the principal that started the Flight';
COMMENT ON COLUMN pipelines.flights.started_by IS 'class=operational; note=the id of the principal that started the Flight';
COMMENT ON COLUMN pipelines.flights.is_cancel_requested IS 'class=operational';
COMMENT ON COLUMN pipelines.flights.cancel_reason IS 'class=operational; note=why a cancel was asked for, in words of the member or a code of the platform';
COMMENT ON COLUMN pipelines.flights.deadline_at IS 'class=operational; note=when the Flight is canceled if it has not finished';
COMMENT ON COLUMN pipelines.flights.version IS 'class=operational';
COMMENT ON COLUMN pipelines.flights.created_at IS 'class=operational';
COMMENT ON COLUMN pipelines.flights.started_at IS 'class=operational; note=when the first step began';
COMMENT ON COLUMN pipelines.flights.finished_at IS 'class=operational';

-- A step attempt: one try of one step of a Flight. The step's current state is its latest attempt. Its status is one of eight and moves
-- only as flight.MoveStep allows.
CREATE TABLE pipelines.step_attempts (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    flight_id uuid NOT NULL,
    step text NOT NULL,
    attempt int4 NOT NULL,
    status text NOT NULL DEFAULT 'pending',
    needs jsonb NOT NULL DEFAULT '[]'::jsonb,
    item_id uuid,
    image_reference text,
    exit_code int4,
    cause text,
    skip_kind text,
    log_object_id uuid,
    station_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    finished_at timestamptz,
    CONSTRAINT step_attempts_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT step_attempts_flight_id_fkey FOREIGN KEY (org_id, flight_id) REFERENCES pipelines.flights (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT step_attempts_step_check CHECK (length(step) BETWEEN 1 AND 100),
    CONSTRAINT step_attempts_attempt_check CHECK (attempt > 0),
    CONSTRAINT step_attempts_status_check CHECK (status IN ('pending', 'queued', 'claimed', 'running', 'succeeded', 'failed', 'skipped', 'canceled')),
    CONSTRAINT step_attempts_needs_check CHECK (jsonb_typeof(needs) = 'array' AND jsonb_array_length(needs) <= 500),
    CONSTRAINT step_attempts_image_reference_check CHECK (image_reference IS NULL OR length(image_reference) BETWEEN 1 AND 200),
    CONSTRAINT step_attempts_cause_check CHECK (cause IS NULL OR length(cause) BETWEEN 1 AND 64),
    CONSTRAINT step_attempts_skip_kind_check CHECK (skip_kind IS NULL OR skip_kind IN ('condition', 'upstream')),
    CONSTRAINT step_attempts_skip_check CHECK ((status = 'skipped') = (skip_kind IS NOT NULL))
);

-- One attempt of a step, once; the steps of a Flight are listed through this index.
CREATE UNIQUE INDEX step_attempts_org_id_flight_id_step_attempt_key ON pipelines.step_attempts (org_id, flight_id, step, attempt);

SELECT kernel.wall('pipelines.step_attempts');

COMMENT ON TABLE pipelines.step_attempts IS 'class=operational; about=the tries of the steps of a Flight, each with its status and how it ended';
COMMENT ON COLUMN pipelines.step_attempts.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_attempts.id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_attempts.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.step_attempts.step IS 'class=operational; note=the name of the step in the definition';
COMMENT ON COLUMN pipelines.step_attempts.attempt IS 'class=operational; note=which try of the step this is, from one';
COMMENT ON COLUMN pipelines.step_attempts.status IS 'class=operational; note=pending, queued, claimed, running, succeeded, failed, skipped or canceled';
COMMENT ON COLUMN pipelines.step_attempts.needs IS 'class=operational; note=the names of the steps this one waits for, a JSON array';
COMMENT ON COLUMN pipelines.step_attempts.item_id IS 'class=operational; note=the queue item a Station holds for the attempt';
COMMENT ON COLUMN pipelines.step_attempts.image_reference IS 'class=operational; note=the image the step ran in, named by the digest the Station pulled it at';
COMMENT ON COLUMN pipelines.step_attempts.exit_code IS 'class=operational';
COMMENT ON COLUMN pipelines.step_attempts.cause IS 'class=operational; note=a code that says why the attempt failed';
COMMENT ON COLUMN pipelines.step_attempts.skip_kind IS 'class=operational; note=why a step was skipped: condition or upstream';
COMMENT ON COLUMN pipelines.step_attempts.log_object_id IS 'class=operational; note=the stored object that holds the log of the attempt';
COMMENT ON COLUMN pipelines.step_attempts.station_id IS 'class=operational; note=the Station that ran the attempt';
COMMENT ON COLUMN pipelines.step_attempts.created_at IS 'class=operational';
COMMENT ON COLUMN pipelines.step_attempts.started_at IS 'class=operational';
COMMENT ON COLUMN pipelines.step_attempts.finished_at IS 'class=operational';
