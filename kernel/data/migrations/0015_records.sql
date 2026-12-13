-- The ledger of the Organizations: one row for each fact that was recorded (a change, a denial, an audited read), written by
-- the same transaction as the change it records, so the entry exists if and only if the change does. Nothing here is ever
-- updated or deleted by the application: the migration runner grants it SELECT and INSERT on these tables and no more, and a
-- test of the catalogue holds the grants of every partition. The rows of an Organization are deleted only when it is deleted,
-- by the erase login, the one login that may delete here, and only while the Organization is being deleted (the guard at the
-- end of this file).
--
-- The table is partitioned by month on txn_at, the database's clock at the start of the writing transaction (the writer's own
-- clock is the column happened_at). The key carries txn_at because a partitioned table's key must hold the partition column.
-- Twenty-four months are made here, from the month this file was written; a job that makes the next months ahead of time and
-- retires old ones is to come, so an insert into a month with no partition is refused until then.
--
-- The facts column holds only what the entry's topic declares, as canonical JSON text read back as jsonb (the sum covers it).
-- actor_ref, on_behalf_ref and token_ref are pseudonymous: ids of principals and credentials, never a name or a secret.
-- The columns scope_item_id, change_id, decision_id and private_commit are part of the entry's form and stay empty until the
-- parts that fill them exist.
CREATE TABLE kernel.record_entries (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    txn_at timestamptz NOT NULL DEFAULT now(),
    happened_at timestamptz NOT NULL,
    topic text NOT NULL,
    outcome text NOT NULL,
    actor_kind text NOT NULL,
    actor_ref uuid,
    on_behalf_ref uuid,
    via text NOT NULL,
    token_ref uuid,
    operation text,
    request text,
    target_topic text NOT NULL,
    target_id uuid NOT NULL,
    scope_item_id uuid,
    change_id uuid,
    decision_id uuid,
    facts jsonb NOT NULL DEFAULT '{}',
    private_commit bytea,
    entry_sum bytea NOT NULL,
    CONSTRAINT record_entries_pkey PRIMARY KEY (org_id, id, txn_at),
    CONSTRAINT record_entries_topic_check CHECK (length(topic) BETWEEN 3 AND 80 AND topic ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){1,4}$'),
    CONSTRAINT record_entries_outcome_check CHECK (outcome IN ('succeeded', 'denied', 'failed')),
    CONSTRAINT record_entries_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor')),
    CONSTRAINT record_entries_via_check CHECK (via IN ('session', 'token', 'oauth', 'mcp', 'station', 'console', 'job', 'cell')),
    CONSTRAINT record_entries_actor_ref_check CHECK (actor_ref IS NOT NULL OR actor_kind = 'system'),
    CONSTRAINT record_entries_operation_check CHECK (operation IS NULL OR length(operation) BETWEEN 1 AND 200),
    CONSTRAINT record_entries_request_check CHECK (request IS NULL OR length(request) BETWEEN 1 AND 200),
    CONSTRAINT record_entries_target_topic_check CHECK (length(target_topic) BETWEEN 1 AND 80 AND target_topic ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*){0,4}$'),
    CONSTRAINT record_entries_facts_check CHECK (jsonb_typeof(facts) = 'object' AND octet_length(facts::text) <= 4096),
    CONSTRAINT record_entries_private_commit_check CHECK (private_commit IS NULL OR octet_length(private_commit) = 32),
    CONSTRAINT record_entries_entry_sum_check CHECK (octet_length(entry_sum) = 32)
) PARTITION BY RANGE (txn_at);

-- Every read of the trail leads with the Organization: one thing's history, one actor's actions, one topic. (The whole trail
-- by time is read through the key.)
CREATE INDEX record_entries_target_id_idx ON kernel.record_entries (org_id, target_id, id);
CREATE INDEX record_entries_actor_ref_idx ON kernel.record_entries (org_id, actor_ref, id);
CREATE INDEX record_entries_topic_idx ON kernel.record_entries (org_id, topic, id);

-- The personal and customer-content fields of an entry, sealed, in a row of their own that can be erased without touching the
-- entry. The table is made now and has no writer yet: the sealing part is not built, and an entry that carries private fields is
-- refused until it is. id is the entry's id; txn_at, like the entry's, is the start of the writing transaction, which the
-- database sets (the application may not name it), so the side row lands in the entry's month.
CREATE TABLE kernel.record_private (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    txn_at timestamptz NOT NULL DEFAULT now(),
    subject_ref uuid,
    fields_sealed bytea NOT NULL,
    CONSTRAINT record_private_pkey PRIMARY KEY (org_id, id, txn_at),
    CONSTRAINT record_private_fields_sealed_check CHECK (octet_length(fields_sealed) >= 62 AND get_byte(fields_sealed, 0) = 1)
) PARTITION BY RANGE (txn_at);

CREATE INDEX record_private_subject_ref_idx ON kernel.record_private (org_id, subject_ref, id);

-- What the two tables hold (docs/classification.md). An entry holds ids, times, closed vocabularies and the facts its kind declares,
-- never free text: a value that is personal or a customer's content is a private field of the entry, sealed in record_private. The
-- references to who acted are pseudonymous ids, personal because they point at a person, and they go with the Organization.
COMMENT ON TABLE kernel.record_entries IS 'class=personal; about=the ledger of each Organization, one entry for each fact recorded in the transaction of the change';
COMMENT ON COLUMN kernel.record_entries.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.id IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.txn_at IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.happened_at IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.topic IS 'class=operational; note=a kind from the catalog the parts declare';
COMMENT ON COLUMN kernel.record_entries.outcome IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.actor_kind IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.actor_ref IS 'class=personal; enc=ref; purpose=saying who acted; retention=org-lifetime; note=the uuid the identity part gives the actor, never a name or an address';
COMMENT ON COLUMN kernel.record_entries.on_behalf_ref IS 'class=personal; enc=ref; purpose=saying for whom the actor acted; retention=org-lifetime; note=the uuid the identity part gives the person, never a name or an address';
COMMENT ON COLUMN kernel.record_entries.via IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.token_ref IS 'class=personal; enc=ref; purpose=saying which credential of the actor was used; retention=org-lifetime; note=the id of a credential, never the credential';
COMMENT ON COLUMN kernel.record_entries.operation IS 'class=operational; note=the name of an operation of the API, from the code';
COMMENT ON COLUMN kernel.record_entries.request IS 'class=operational; note=the id of the request, made by the server';
COMMENT ON COLUMN kernel.record_entries.target_topic IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.target_id IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.scope_item_id IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.change_id IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.decision_id IS 'class=operational';
COMMENT ON COLUMN kernel.record_entries.facts IS 'class=operational; note=only the facts the kind declares, a personal or customer value is a private field, sealed in record_private';
COMMENT ON COLUMN kernel.record_entries.private_commit IS 'class=operational; note=a sum over the sealed side row so the entry sum covers it, empty until the sealing part exists';
COMMENT ON COLUMN kernel.record_entries.entry_sum IS 'class=operational';

COMMENT ON TABLE kernel.record_private IS 'class=personal; about=the private fields of an entry, sealed, in a row that can be erased without the entry';
COMMENT ON COLUMN kernel.record_private.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.record_private.id IS 'class=operational';
COMMENT ON COLUMN kernel.record_private.txn_at IS 'class=operational';
COMMENT ON COLUMN kernel.record_private.subject_ref IS 'class=personal; enc=ref; purpose=finding the private fields about one person to erase them; retention=org-lifetime';
COMMENT ON COLUMN kernel.record_private.fields_sealed IS 'class=personal; enc=sealed; purpose=the personal and customer fields of an entry; retention=org-lifetime; note=sealed under the key of the Organization';

CREATE TABLE kernel.record_entries_2026_12 PARTITION OF kernel.record_entries FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_01 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_02 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_03 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-04-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_04 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-04-01 00:00:00+00') TO ('2027-05-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_05 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-05-01 00:00:00+00') TO ('2027-06-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_06 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-06-01 00:00:00+00') TO ('2027-07-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_07 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-07-01 00:00:00+00') TO ('2027-08-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_08 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-08-01 00:00:00+00') TO ('2027-09-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_09 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-09-01 00:00:00+00') TO ('2027-10-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_10 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-10-01 00:00:00+00') TO ('2027-11-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_11 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-11-01 00:00:00+00') TO ('2027-12-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2027_12 PARTITION OF kernel.record_entries FOR VALUES FROM ('2027-12-01 00:00:00+00') TO ('2028-01-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_01 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-01-01 00:00:00+00') TO ('2028-02-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_02 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-02-01 00:00:00+00') TO ('2028-03-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_03 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-03-01 00:00:00+00') TO ('2028-04-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_04 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-04-01 00:00:00+00') TO ('2028-05-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_05 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-05-01 00:00:00+00') TO ('2028-06-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_06 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-06-01 00:00:00+00') TO ('2028-07-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_07 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-07-01 00:00:00+00') TO ('2028-08-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_08 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-08-01 00:00:00+00') TO ('2028-09-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_09 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-09-01 00:00:00+00') TO ('2028-10-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_10 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-10-01 00:00:00+00') TO ('2028-11-01 00:00:00+00');
CREATE TABLE kernel.record_entries_2028_11 PARTITION OF kernel.record_entries FOR VALUES FROM ('2028-11-01 00:00:00+00') TO ('2028-12-01 00:00:00+00');

CREATE TABLE kernel.record_private_2026_12 PARTITION OF kernel.record_private FOR VALUES FROM ('2026-12-01 00:00:00+00') TO ('2027-01-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_01 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_02 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_03 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-04-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_04 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-04-01 00:00:00+00') TO ('2027-05-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_05 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-05-01 00:00:00+00') TO ('2027-06-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_06 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-06-01 00:00:00+00') TO ('2027-07-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_07 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-07-01 00:00:00+00') TO ('2027-08-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_08 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-08-01 00:00:00+00') TO ('2027-09-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_09 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-09-01 00:00:00+00') TO ('2027-10-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_10 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-10-01 00:00:00+00') TO ('2027-11-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_11 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-11-01 00:00:00+00') TO ('2027-12-01 00:00:00+00');
CREATE TABLE kernel.record_private_2027_12 PARTITION OF kernel.record_private FOR VALUES FROM ('2027-12-01 00:00:00+00') TO ('2028-01-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_01 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-01-01 00:00:00+00') TO ('2028-02-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_02 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-02-01 00:00:00+00') TO ('2028-03-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_03 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-03-01 00:00:00+00') TO ('2028-04-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_04 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-04-01 00:00:00+00') TO ('2028-05-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_05 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-05-01 00:00:00+00') TO ('2028-06-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_06 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-06-01 00:00:00+00') TO ('2028-07-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_07 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-07-01 00:00:00+00') TO ('2028-08-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_08 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-08-01 00:00:00+00') TO ('2028-09-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_09 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-09-01 00:00:00+00') TO ('2028-10-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_10 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-10-01 00:00:00+00') TO ('2028-11-01 00:00:00+00');
CREATE TABLE kernel.record_private_2028_11 PARTITION OF kernel.record_private FOR VALUES FROM ('2028-11-01 00:00:00+00') TO ('2028-12-01 00:00:00+00');

SELECT kernel.wall('kernel.record_entries');
SELECT kernel.wall('kernel.record_private');
SELECT kernel.wall('kernel.record_entries_2026_12');
SELECT kernel.wall('kernel.record_entries_2027_01');
SELECT kernel.wall('kernel.record_entries_2027_02');
SELECT kernel.wall('kernel.record_entries_2027_03');
SELECT kernel.wall('kernel.record_entries_2027_04');
SELECT kernel.wall('kernel.record_entries_2027_05');
SELECT kernel.wall('kernel.record_entries_2027_06');
SELECT kernel.wall('kernel.record_entries_2027_07');
SELECT kernel.wall('kernel.record_entries_2027_08');
SELECT kernel.wall('kernel.record_entries_2027_09');
SELECT kernel.wall('kernel.record_entries_2027_10');
SELECT kernel.wall('kernel.record_entries_2027_11');
SELECT kernel.wall('kernel.record_entries_2027_12');
SELECT kernel.wall('kernel.record_entries_2028_01');
SELECT kernel.wall('kernel.record_entries_2028_02');
SELECT kernel.wall('kernel.record_entries_2028_03');
SELECT kernel.wall('kernel.record_entries_2028_04');
SELECT kernel.wall('kernel.record_entries_2028_05');
SELECT kernel.wall('kernel.record_entries_2028_06');
SELECT kernel.wall('kernel.record_entries_2028_07');
SELECT kernel.wall('kernel.record_entries_2028_08');
SELECT kernel.wall('kernel.record_entries_2028_09');
SELECT kernel.wall('kernel.record_entries_2028_10');
SELECT kernel.wall('kernel.record_entries_2028_11');
SELECT kernel.wall('kernel.record_private_2026_12');
SELECT kernel.wall('kernel.record_private_2027_01');
SELECT kernel.wall('kernel.record_private_2027_02');
SELECT kernel.wall('kernel.record_private_2027_03');
SELECT kernel.wall('kernel.record_private_2027_04');
SELECT kernel.wall('kernel.record_private_2027_05');
SELECT kernel.wall('kernel.record_private_2027_06');
SELECT kernel.wall('kernel.record_private_2027_07');
SELECT kernel.wall('kernel.record_private_2027_08');
SELECT kernel.wall('kernel.record_private_2027_09');
SELECT kernel.wall('kernel.record_private_2027_10');
SELECT kernel.wall('kernel.record_private_2027_11');
SELECT kernel.wall('kernel.record_private_2027_12');
SELECT kernel.wall('kernel.record_private_2028_01');
SELECT kernel.wall('kernel.record_private_2028_02');
SELECT kernel.wall('kernel.record_private_2028_03');
SELECT kernel.wall('kernel.record_private_2028_04');
SELECT kernel.wall('kernel.record_private_2028_05');
SELECT kernel.wall('kernel.record_private_2028_06');
SELECT kernel.wall('kernel.record_private_2028_07');
SELECT kernel.wall('kernel.record_private_2028_08');
SELECT kernel.wall('kernel.record_private_2028_09');
SELECT kernel.wall('kernel.record_private_2028_10');
SELECT kernel.wall('kernel.record_private_2028_11');

-- The guard of the ledger's erasure: a row is deleted only while its Organization is being deleted. The erase login is the only
-- login with the right to delete here, and row-level security holds it to the Organization its transaction is bound to; this
-- guard holds it, in the database, to an Organization in the state 'deleting', so a delete of the ledger of a live, suspended or
-- already deleted Organization is refused whoever runs it. It reads the state with the rights of the one who deletes; the table of
-- Organizations is not walled, so it reads the state of the row's own Organization whatever the session is bound to. A trigger on
-- the partitioned table is made on every partition, those made later included.
CREATE FUNCTION kernel.ledger_erasable() RETURNS trigger
LANGUAGE plpgsql
SECURITY INVOKER
SET search_path = pg_catalog
AS $erasable$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM kernel.organizations o WHERE o.id = OLD.org_id AND o.state = 'deleting') THEN
        RAISE EXCEPTION 'the ledger of an Organization is erased only while the Organization is being deleted'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN OLD;
END
$erasable$;

CREATE TRIGGER record_entries_erasable BEFORE DELETE ON kernel.record_entries
    FOR EACH ROW EXECUTE FUNCTION kernel.ledger_erasable();
CREATE TRIGGER record_private_erasable BEFORE DELETE ON kernel.record_private
    FOR EACH ROW EXECUTE FUNCTION kernel.ledger_erasable();
