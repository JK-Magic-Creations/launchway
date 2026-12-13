-- The installation's own trail: one row for each use of global work (making, renaming, suspending and deleting an
-- Organization, setting its limits, listing, sweeping), written by the transaction of the work itself. It replaces the outbox
-- that kept this trail before: nothing reads it back in an order that late commits could upset, and nothing removes a row.
--
-- It holds ids, times, kinds and operational facts only, never an Organization's content, so it sits outside the wall (it is
-- listed in the rules with its reason). The application may insert and read, never change or remove a row; the migration runner
-- sets those rights, for every partition. The table is partitioned by month on txn_at, like the ledger of the Organizations, with
-- the same twenty-four months and the same rule for what is to come.
CREATE TABLE kernel.cell_entries (
    id uuid NOT NULL,
    txn_at timestamptz NOT NULL DEFAULT now(),
    happened_at timestamptz NOT NULL,
    cell text NOT NULL,
    topic text NOT NULL,
    actor_kind text NOT NULL,
    operator_ref uuid,
    subject_org_id uuid,
    facts jsonb NOT NULL DEFAULT '{}',
    entry_sum bytea NOT NULL,
    CONSTRAINT cell_entries_pkey PRIMARY KEY (id, txn_at),
    CONSTRAINT cell_entries_cell_check CHECK (cell ~ '^[a-z][a-z0-9]*(-[a-z0-9]+)*$' AND length(cell) <= 40),
    CONSTRAINT cell_entries_topic_check CHECK (length(topic) BETWEEN 3 AND 100 AND topic ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){1,4}$'),
    CONSTRAINT cell_entries_actor_kind_check CHECK (actor_kind IN ('system', 'operator')),
    CONSTRAINT cell_entries_facts_check CHECK (jsonb_typeof(facts) = 'object' AND octet_length(facts::text) <= 4096),
    CONSTRAINT cell_entries_entry_sum_check CHECK (octet_length(entry_sum) = 32)
) PARTITION BY RANGE (txn_at);

-- What the trail holds (docs/classification.md): ids, times, kinds and operational facts, never an Organization's content. The
-- operator is named by a pseudonymous id; the trail keeps every row, so the reference lives as long as its row.
COMMENT ON TABLE kernel.cell_entries IS 'class=personal; about=the installation trail, one entry for each use of global work';
COMMENT ON COLUMN kernel.cell_entries.id IS 'class=operational';
COMMENT ON COLUMN kernel.cell_entries.txn_at IS 'class=operational';
COMMENT ON COLUMN kernel.cell_entries.happened_at IS 'class=operational';
COMMENT ON COLUMN kernel.cell_entries.cell IS 'class=operational';
COMMENT ON COLUMN kernel.cell_entries.topic IS 'class=operational; note=a reason from the kernel own list of reasons';
COMMENT ON COLUMN kernel.cell_entries.actor_kind IS 'class=operational';
COMMENT ON COLUMN kernel.cell_entries.operator_ref IS 'class=personal; enc=ref; purpose=saying which operator did the work; retention=row-lifetime; note=the uuid the identity part gives the operator, never a name or an address';
COMMENT ON COLUMN kernel.cell_entries.subject_org_id IS 'class=operational';
COMMENT ON COLUMN kernel.cell_entries.facts IS 'class=operational; note=ids, counts and states only, never an Organization content';
COMMENT ON COLUMN kernel.cell_entries.entry_sum IS 'class=operational';

CREATE TABLE kernel.cell_entries_2026_12 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_01 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_02 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_03 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-04-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_04 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-04-01 00:00:00+00') TO ('2027-05-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_05 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-05-01 00:00:00+00') TO ('2027-06-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_06 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-06-01 00:00:00+00') TO ('2027-07-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_07 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-07-01 00:00:00+00') TO ('2027-08-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_08 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-08-01 00:00:00+00') TO ('2027-09-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_09 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-09-01 00:00:00+00') TO ('2027-10-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_10 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-10-01 00:00:00+00') TO ('2027-11-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_11 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-11-01 00:00:00+00') TO ('2027-12-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2027_12 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2027-12-01 00:00:00+00') TO ('2028-01-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_01 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-01-01 00:00:00+00') TO ('2028-02-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_02 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-02-01 00:00:00+00') TO ('2028-03-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_03 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-03-01 00:00:00+00') TO ('2028-04-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_04 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-04-01 00:00:00+00') TO ('2028-05-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_05 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-05-01 00:00:00+00') TO ('2028-06-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_06 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-06-01 00:00:00+00') TO ('2028-07-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_07 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-07-01 00:00:00+00') TO ('2028-08-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_08 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-08-01 00:00:00+00') TO ('2028-09-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_09 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-09-01 00:00:00+00') TO ('2028-10-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_10 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-10-01 00:00:00+00') TO ('2028-11-01 00:00:00+00');
CREATE TABLE kernel.cell_entries_2028_11 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2028-11-01 00:00:00+00') TO ('2028-12-01 00:00:00+00');

-- The guard of the door that records nothing. Housekeeping (heartbeats, turns, clearing expired keys) runs in a transaction that
-- writes no entry, and the tenancy part marks such a transaction with the transaction-local setting launchway.housekeep. A change
-- that must be recorded (to an Organization, its limits, the reserved words) is refused under that mark, whoever runs it, so
-- nothing but bookkeeping can pass through that door unrecorded.
CREATE FUNCTION kernel.refuse_unrecorded() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $unrecorded$
BEGIN
    IF current_setting('launchway.housekeep', true) = 'on' THEN
        RAISE EXCEPTION 'a change to % is recorded, and housekeeping records nothing', TG_TABLE_NAME
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END
$unrecorded$;

CREATE TRIGGER organizations_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.organizations
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER organization_limits_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.organization_limits
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
CREATE TRIGGER reserved_slugs_recorded BEFORE INSERT OR UPDATE OR DELETE ON kernel.reserved_slugs
    FOR EACH ROW EXECUTE FUNCTION kernel.refuse_unrecorded();
