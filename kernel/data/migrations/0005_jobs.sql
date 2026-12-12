-- Background work. One table of jobs, walled like any table of an Organization, and three small tables that belong to
-- the installation as a whole: the Organizations that have work (what the claim path walks), the schedules that fire
-- once per period, and the singletons. The reasons for each global table are in quality/rules.json; docs/jobs.md says
-- how they fit together.

-- A job. It exists if and only if the transaction that enqueued it committed. A finished job is deleted, so the table
-- holds work still to do (scheduled, pending, running) and work that needs a person (failed, parked).
--
--   scheduled   waiting for its run_at
--   pending     ready: run_at has passed (the claim reads only these, in priority order, from one index)
--   running     claimed: a lease that ends at lease_expires_at, and a fence that grows with every claim
--   failed      out of attempts; last_error says why (bounded)
--   parked      the kind or the version of the payload is not known to the server that claimed it; park_reason says which
CREATE TABLE kernel.jobs (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    topic text NOT NULL,
    payload_version int4 NOT NULL,
    payload bytea NOT NULL,
    state text NOT NULL DEFAULT 'pending',
    priority int4 NOT NULL DEFAULT 0,
    run_at timestamptz NOT NULL,
    dedup_key text,
    attempts int4 NOT NULL DEFAULT 0,
    -- how many times a server that did not know the kind or the version handed the job back to be tried on another
    releases int4 NOT NULL DEFAULT 0,
    max_attempts int4 NOT NULL,
    timeout_ms bigint NOT NULL,
    fence bigint NOT NULL DEFAULT 0,
    lease_expires_at timestamptz,
    leased_by text,
    last_error text,
    park_reason text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT jobs_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT jobs_state_check CHECK (state IN ('scheduled', 'pending', 'running', 'failed', 'parked')),
    CONSTRAINT jobs_topic_check CHECK (length(topic) BETWEEN 1 AND 100),
    CONSTRAINT jobs_payload_version_check CHECK (payload_version >= 1),
    CONSTRAINT jobs_payload_check CHECK (octet_length(payload) <= 65536),
    CONSTRAINT jobs_max_attempts_check CHECK (max_attempts >= 1),
    CONSTRAINT jobs_attempts_check CHECK (attempts >= 0),
    CONSTRAINT jobs_timeout_ms_check CHECK (timeout_ms > 0),
    CONSTRAINT jobs_dedup_key_check CHECK (dedup_key IS NULL OR length(dedup_key) BETWEEN 1 AND 200),
    CONSTRAINT jobs_last_error_check CHECK (last_error IS NULL OR length(last_error) <= 2000),
    CONSTRAINT jobs_park_reason_check CHECK (park_reason IS NULL OR length(park_reason) <= 500),
    CONSTRAINT jobs_lease_check CHECK (state <> 'running' OR lease_expires_at IS NOT NULL)
) WITH (fillfactor = 80, autovacuum_vacuum_scale_factor = 0.01, autovacuum_vacuum_threshold = 1000, autovacuum_analyze_scale_factor = 0.02);

-- The next job of an Organization to run: the first entry of this index, with no filter and no sort.
CREATE INDEX jobs_org_id_priority_run_at_id_idx ON kernel.jobs (org_id, priority DESC, run_at, id) WHERE state = 'pending';
-- The jobs of an Organization that become ready next.
CREATE INDEX jobs_org_id_run_at_idx ON kernel.jobs (org_id, run_at) WHERE state = 'scheduled';
-- The leases of an Organization that end next, and how many of its jobs are running.
CREATE INDEX jobs_org_id_lease_expires_at_idx ON kernel.jobs (org_id, lease_expires_at) WHERE state = 'running';
-- One pending job for each key of a kind in an Organization.
CREATE UNIQUE INDEX jobs_org_id_topic_dedup_key_key ON kernel.jobs (org_id, topic, dedup_key) WHERE dedup_key IS NOT NULL AND state IN ('scheduled', 'pending');
-- The jobs that need a person, in order.
CREATE INDEX jobs_org_id_id_idx ON kernel.jobs (org_id, id) WHERE state IN ('failed', 'parked');

SELECT kernel.wall('kernel.jobs');

-- The Organizations that have work, and nothing else: no payload, no name, only when the Organization needs attention.
-- An Organization with no job to run has no row (an idle Organization costs nothing); a row appears when a job is
-- enqueued and goes when the last one is done. The claim path reads this table, not the jobs, to decide whose turn it is.
--
--   is_ready   there is a pending job and room to run it: the Organization is in the round
--   is_full    a pending job waits for a running one to end (the Organization is at its limit of running jobs)
--   due_at     when the Organization next needs a look: a scheduled job becomes ready, a lease ends, a full or
--              suspended Organization is looked at again
--   weight     how many turns the Organization gets in each pass over the round
--
-- A turn writes nothing here: servers walk the Organizations that are ready in the order of their ids, each from where it
-- stopped, so the table has a row version made only when an Organization's state changes, not once for every job claimed. The
-- tables that are written all the time are tuned for it: pages left room for updates (fillfactor), and vacuumed after a
-- small number of dead rows instead of a fraction of the table.
CREATE TABLE kernel.job_orgs (
    organization_id uuid NOT NULL,
    is_ready bool NOT NULL,
    is_full bool NOT NULL DEFAULT false,
    due_at timestamptz NOT NULL,
    weight int4 NOT NULL DEFAULT 20,
    CONSTRAINT job_orgs_pkey PRIMARY KEY (organization_id),
    CONSTRAINT job_orgs_weight_check CHECK (weight BETWEEN 1 AND 1000000)
) WITH (fillfactor = 70, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200, autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 500);

-- The table of the round is global (the claim path reads it with no Organization bound), so the wall does not keep one Organization
-- out of another's row. This does: a transaction bound to an Organization writes only that Organization's row, whatever the
-- statement says; work bound to none (the claim path, the sweep) writes any row.
CREATE FUNCTION kernel.job_orgs_bound() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog
AS $$
DECLARE
    bound uuid := nullif(current_setting('launchway.org', true), '')::uuid;
    row_org uuid := CASE WHEN TG_OP = 'DELETE' THEN OLD.organization_id ELSE NEW.organization_id END;
BEGIN
    IF bound IS NOT NULL AND bound <> row_org THEN
        RAISE EXCEPTION 'a transaction bound to one Organization writes only that Organization''s row of the round or of the counts'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER job_orgs_bound BEFORE INSERT OR UPDATE OR DELETE ON kernel.job_orgs
    FOR EACH ROW EXECUTE FUNCTION kernel.job_orgs_bound();

-- A wake: a row that says an Organization has work, or that a job of an Organization at its limit ended. A request (an enqueue, a
-- retry) and the server's own writes (a failed try, a hand-back, an end) only ever add a row here: none of them takes a lock on the
-- Organization's row of the round, so no transaction of an Organization's requests can stop its own jobs, or anyone's, from being
-- claimed. The server reads the wakes of an Organization in a transaction of that Organization, writes what they say into its row of the
-- round, and removes them in the same transaction: a wake is never lost (it goes only with the write it asks for), and one the server
-- could not apply because the row was held stays and is applied on a later pass.
--
--   is_ready     a job is ready: the Organization is in the round (unless it is at its limit)
--   is_full_clear  a job ended: an Organization that was at its limit is in the round again
--   due_at       when the Organization next needs a look (now for a ready job)
CREATE TABLE kernel.job_wakes (
    id uuid NOT NULL,
    organization_id uuid NOT NULL,
    is_ready bool NOT NULL,
    is_full_clear bool NOT NULL,
    due_at timestamptz NOT NULL,
    CONSTRAINT job_wakes_pkey PRIMARY KEY (id)
) WITH (fillfactor = 100, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200, autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 500);

CREATE INDEX job_wakes_organization_id_id_idx ON kernel.job_wakes (organization_id, id);
-- A server reads the wakes of its own buckets (the last hex digit of the Organization's id) from this index, never those of the others,
-- and finds the Organizations with old unapplied wakes, of any bucket, one probe for each Organization, from the next.
CREATE INDEX job_wakes_bucket_idx ON kernel.job_wakes ((position(substring(organization_id::text from 36 for 1) in '0123456789abcdef') - 1), organization_id);
CREATE INDEX job_wakes_organization_id_due_at_idx ON kernel.job_wakes (organization_id, due_at);

CREATE TRIGGER job_wakes_bound BEFORE INSERT OR UPDATE OR DELETE ON kernel.job_wakes
    FOR EACH ROW EXECUTE FUNCTION kernel.job_orgs_bound();

-- The servers of the cell that are alive: each writes its row now and then, and the servers that have a row that is recent share the
-- round between them (each takes the Organizations whose place among the ready ones its own place among the servers names), so two
-- servers do not visit the same Organizations at the same time.
CREATE TABLE kernel.job_servers (
    id uuid NOT NULL,
    name text NOT NULL,
    seen_at timestamptz NOT NULL,
    is_saturated bool NOT NULL DEFAULT false,
    CONSTRAINT job_servers_pkey PRIMARY KEY (id),
    CONSTRAINT job_servers_name_key UNIQUE (name),
    CONSTRAINT job_servers_name_check CHECK (length(name) BETWEEN 1 AND 200)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 20);

-- The rows of servers that were killed are removed by the servers that live, by the time they were seen.
CREATE INDEX job_servers_seen_at_idx ON kernel.job_servers (seen_at);

-- How many jobs each Organization has in each state, and when its oldest ready job was due: what the operator reads to see the
-- whole cell without counting the jobs. The changes are written by triggers on the jobs table, in the statement that changes the
-- jobs, as rows that are only ever added (kernel.job_count_changes): adding a row waits for nothing, so no transaction that
-- changes a job ever waits for another to end, whatever the Organization's request transactions hold, and the workers of one busy
-- Organization do not take turns on one row. The server folds the changes into the Organization's row of kernel.job_counts, a
-- few at a time; the cell's numbers are the sum of both.
CREATE TABLE kernel.job_counts (
    organization_id uuid NOT NULL,
    scheduled bigint NOT NULL DEFAULT 0,
    pending bigint NOT NULL DEFAULT 0,
    running bigint NOT NULL DEFAULT 0,
    failed bigint NOT NULL DEFAULT 0,
    parked bigint NOT NULL DEFAULT 0,
    oldest_ready_at timestamptz,
    CONSTRAINT job_counts_pkey PRIMARY KEY (organization_id),
    CONSTRAINT job_counts_counts_check CHECK (scheduled >= 0 AND pending >= 0 AND running >= 0 AND failed >= 0 AND parked >= 0)
) WITH (fillfactor = 70, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200, autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 500);

CREATE TRIGGER job_counts_bound BEFORE INSERT OR UPDATE OR DELETE ON kernel.job_counts
    FOR EACH ROW EXECUTE FUNCTION kernel.job_orgs_bound();

-- A change of the counts of one Organization: what one statement added to each state or took from it, and the earliest time of the
-- ready jobs it added (joined_oldest_at) and of the ones it took from the ready (left_oldest_at).
CREATE TABLE kernel.job_count_changes (
    id uuid NOT NULL,
    organization_id uuid NOT NULL,
    scheduled bigint NOT NULL,
    pending bigint NOT NULL,
    running bigint NOT NULL,
    failed bigint NOT NULL,
    parked bigint NOT NULL,
    joined_oldest_at timestamptz,
    left_oldest_at timestamptz,
    changed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT job_count_changes_pkey PRIMARY KEY (id)
) WITH (fillfactor = 70, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 200, autovacuum_analyze_scale_factor = 0, autovacuum_analyze_threshold = 500);

CREATE INDEX job_count_changes_organization_id_idx ON kernel.job_count_changes (organization_id);
CREATE INDEX job_count_changes_bucket_idx ON kernel.job_count_changes ((position(substring(organization_id::text from 36 for 1) in '0123456789abcdef') - 1), organization_id);
-- The age of the oldest change nobody has folded: the first entry of this index.
CREATE INDEX job_count_changes_changed_at_idx ON kernel.job_count_changes (changed_at);

CREATE TRIGGER job_count_changes_bound BEFORE INSERT OR UPDATE OR DELETE ON kernel.job_count_changes
    FOR EACH ROW EXECUTE FUNCTION kernel.job_orgs_bound();

CREATE FUNCTION kernel.job_counts_inserted() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog
AS $$
BEGIN
    INSERT INTO kernel.job_count_changes (id, organization_id, scheduled, pending, running, failed, parked, joined_oldest_at)
    SELECT gen_random_uuid(), n.org_id,
        count(*) FILTER (WHERE n.state = 'scheduled'), count(*) FILTER (WHERE n.state = 'pending'),
        count(*) FILTER (WHERE n.state = 'running'), count(*) FILTER (WHERE n.state = 'failed'),
        count(*) FILTER (WHERE n.state = 'parked'), min(n.run_at) FILTER (WHERE n.state = 'pending')
    FROM new_rows n GROUP BY n.org_id;
    RETURN NULL;
END;
$$;

CREATE FUNCTION kernel.job_counts_deleted() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog
AS $$
BEGIN
    INSERT INTO kernel.job_count_changes (id, organization_id, scheduled, pending, running, failed, parked, left_oldest_at)
    SELECT gen_random_uuid(), o.org_id,
        -count(*) FILTER (WHERE o.state = 'scheduled'), -count(*) FILTER (WHERE o.state = 'pending'),
        -count(*) FILTER (WHERE o.state = 'running'), -count(*) FILTER (WHERE o.state = 'failed'),
        -count(*) FILTER (WHERE o.state = 'parked'), min(o.run_at) FILTER (WHERE o.state = 'pending')
    FROM old_rows o GROUP BY o.org_id;
    RETURN NULL;
END;
$$;

CREATE FUNCTION kernel.job_counts_updated() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog
AS $$
BEGIN
    INSERT INTO kernel.job_count_changes (id, organization_id, scheduled, pending, running, failed, parked, joined_oldest_at, left_oldest_at)
    SELECT gen_random_uuid(), m.org_id,
        count(*) FILTER (WHERE m.new_state = 'scheduled') - count(*) FILTER (WHERE m.old_state = 'scheduled'),
        count(*) FILTER (WHERE m.new_state = 'pending') - count(*) FILTER (WHERE m.old_state = 'pending'),
        count(*) FILTER (WHERE m.new_state = 'running') - count(*) FILTER (WHERE m.old_state = 'running'),
        count(*) FILTER (WHERE m.new_state = 'failed') - count(*) FILTER (WHERE m.old_state = 'failed'),
        count(*) FILTER (WHERE m.new_state = 'parked') - count(*) FILTER (WHERE m.old_state = 'parked'),
        min(m.new_run_at) FILTER (WHERE m.new_state = 'pending'), min(m.old_run_at) FILTER (WHERE m.old_state = 'pending')
    FROM (
        SELECT o.org_id, o.state AS old_state, o.run_at AS old_run_at, n.state AS new_state, n.run_at AS new_run_at
        FROM old_rows o JOIN new_rows n ON n.org_id = o.org_id AND n.id = o.id
        WHERE o.state <> n.state
    ) m
    GROUP BY m.org_id;
    RETURN NULL;
END;
$$;

CREATE TRIGGER jobs_counted_on_insert AFTER INSERT ON kernel.jobs
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_inserted();
CREATE TRIGGER jobs_counted_on_update AFTER UPDATE ON kernel.jobs
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_updated();
CREATE TRIGGER jobs_counted_on_delete AFTER DELETE ON kernel.jobs
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION kernel.job_counts_deleted();

-- Whose turn it is: the entries after the one a server stopped at, no filter.
CREATE INDEX job_orgs_ready_organization_id_idx ON kernel.job_orgs (organization_id) WHERE is_ready;
-- Who is due for a look: the first entry, no filter.
CREATE INDEX job_orgs_due_at_idx ON kernel.job_orgs (due_at) WHERE NOT is_ready;

-- A schedule of the whole cell: it fires once for each period however many servers run, decided by one UPDATE on the
-- database's clock. A late start leaves late_ms, missed_periods and late_reason.
CREATE TABLE kernel.job_schedules (
    id uuid NOT NULL,
    name text NOT NULL,
    period_ms bigint NOT NULL,
    next_at timestamptz NOT NULL,
    fence bigint NOT NULL DEFAULT 0,
    last_fired_at timestamptz,
    fired_by text,
    running_until_at timestamptz,
    last_finished_at timestamptz,
    late_ms bigint NOT NULL DEFAULT 0,
    missed_periods int4 NOT NULL DEFAULT 0,
    late_reason text,
    CONSTRAINT job_schedules_pkey PRIMARY KEY (id),
    CONSTRAINT job_schedules_name_key UNIQUE (name),
    CONSTRAINT job_schedules_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT job_schedules_period_ms_check CHECK (period_ms >= 1000),
    CONSTRAINT job_schedules_late_reason_check CHECK (late_reason IS NULL OR late_reason IN ('server_down', 'queue_backed_up'))
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 20);

CREATE INDEX job_schedules_next_at_idx ON kernel.job_schedules (next_at);

-- A singleton: one server of the cell holds the lease and runs it; the fence grows each time the holder changes.
CREATE TABLE kernel.job_singletons (
    id uuid NOT NULL,
    name text NOT NULL,
    holder text NOT NULL,
    fence bigint NOT NULL,
    lease_expires_at timestamptz NOT NULL,
    CONSTRAINT job_singletons_pkey PRIMARY KEY (id),
    CONSTRAINT job_singletons_name_key UNIQUE (name),
    CONSTRAINT job_singletons_name_check CHECK (length(name) BETWEEN 1 AND 100)
) WITH (fillfactor = 50, autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 20);
