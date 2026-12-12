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
