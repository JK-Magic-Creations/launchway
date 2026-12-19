-- The credential of a role server's replica: a signed, bound call (an assertion in an Authorization header of the scheme Role).
--
-- Four things are added here, before the rollout. A replica keeps the key it moved away from, and when it moved, so a use of that key
-- after the move is refused and recorded, and a call it made before the move is refused without an alarm. Two tables of the
-- installation hold what the credential needs between requests: when each replica was last seen, and how often the key a replica
-- left was used since. And the ledger learns a replica of a role server as an actor and as a way in (role): the two lists of words
-- are widened, which no older build can be refused by, and the widened checks are validated after the rollout (0055).

-- The key a replica moved away from, kept until the replica moves again: a use of it is refused, and recorded once.
ALTER TABLE kernel.role_replicas ADD COLUMN previous_public_key bytea;
ALTER TABLE kernel.role_replicas ADD COLUMN previous_key_version int4;
ALTER TABLE kernel.role_replicas ADD COLUMN previous_key_used_at timestamptz;
ALTER TABLE kernel.role_replicas ADD COLUMN rotated_at timestamptz;
COMMENT ON COLUMN kernel.role_replicas.previous_public_key IS 'class=operational; note=the public key before the last rotation, so a use of it is seen: it proves a signature and lets nobody in';
COMMENT ON COLUMN kernel.role_replicas.previous_key_version IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.previous_key_used_at IS 'class=operational; note=when a use of the previous key was first seen and recorded, once for each rotation';
COMMENT ON COLUMN kernel.role_replicas.rotated_at IS 'class=operational; note=when the key was last rotated: a call of the previous key signed before it is the replica own, and one signed after it is not';

-- When a replica was last seen, written at most once a period by its requests: bookkeeping, apart from the replica's recorded identity,
-- so a request that only proves the replica is alive records nothing.
CREATE TABLE kernel.role_seen (
    replica_id uuid NOT NULL,
    seen_at timestamptz NOT NULL,
    CONSTRAINT role_seen_pkey PRIMARY KEY (replica_id),
    CONSTRAINT role_seen_replica_id_fkey FOREIGN KEY (replica_id) REFERENCES kernel.role_replicas (id) ON DELETE CASCADE ON UPDATE CASCADE
);

COMMENT ON TABLE kernel.role_seen IS 'class=operational; about=when each replica of a role server was last seen';
COMMENT ON COLUMN kernel.role_seen.replica_id IS 'class=operational';
COMMENT ON COLUMN kernel.role_seen.seen_at IS 'class=operational';

-- How often the key a replica left was used after the move, as it was seen: the first use is an entry of the Organization's ledger or of
-- the installation's trail, the later ones are counted here, at most once a minute, so repeated use stays visible and floods nothing.
-- Bookkeeping, apart from the replica's recorded identity, so counting records nothing.
CREATE TABLE kernel.role_old_key_uses (
    replica_id uuid NOT NULL,
    key_version int4 NOT NULL,
    uses int4 NOT NULL,
    last_used_at timestamptz NOT NULL,
    CONSTRAINT role_old_key_uses_pkey PRIMARY KEY (replica_id),
    CONSTRAINT role_old_key_uses_replica_id_fkey FOREIGN KEY (replica_id) REFERENCES kernel.role_replicas (id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT role_old_key_uses_check CHECK (key_version >= 1 AND uses >= 1)
);

COMMENT ON TABLE kernel.role_old_key_uses IS 'class=operational; about=how often the key a replica left was used since, counted at most once a minute';
COMMENT ON COLUMN kernel.role_old_key_uses.replica_id IS 'class=operational';
COMMENT ON COLUMN kernel.role_old_key_uses.key_version IS 'class=operational; note=the version of the key that was left, so a count of an earlier rotation starts again';
COMMENT ON COLUMN kernel.role_old_key_uses.uses IS 'class=operational';
COMMENT ON COLUMN kernel.role_old_key_uses.last_used_at IS 'class=operational';

-- The ledger learns the replica of a role server as an actor and as a way in (role), so what a replica did in an Organization's ledger
-- names it. Each list of words is widened: the old constraint is dropped and one that lists every word it did and one more is added NOT
-- VALID, in this file, which no older build's write can fail, because every word it writes is in the new list. The two are validated
-- by 0055, after the rollout. The migration runner holds the file to its lock_timeout, as it does every file; a file sets none of its own.
ALTER TABLE kernel.record_entries DROP CONSTRAINT record_entries_actor_kind_check;
ALTER TABLE kernel.record_entries DROP CONSTRAINT record_entries_via_check;
ALTER TABLE kernel.record_entries ADD CONSTRAINT record_entries_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role')) NOT VALID;
ALTER TABLE kernel.record_entries ADD CONSTRAINT record_entries_via_check CHECK (via IN ('session', 'token', 'oauth', 'mcp', 'station', 'console', 'job', 'cell', 'role')) NOT VALID;
