-- The credential of a role server's replica: a signed, bound call (an assertion in an Authorization header of the scheme Role).
--
-- Two things are added here, before the rollout. A replica keeps the key it moved away from for one more use to be refused and
-- recorded, so a key that was copied before a rotation is seen once it is used, and never accepted. And a table of the installation
-- holds what the credential needs between requests: when each replica was last seen. The next file lets the ledger name a replica as
-- an actor, after the rollout.

-- The key a replica moved away from, kept until the replica moves again: a use of it is refused, and recorded once.
ALTER TABLE kernel.role_replicas ADD COLUMN previous_public_key bytea;
ALTER TABLE kernel.role_replicas ADD COLUMN previous_key_version int4;
ALTER TABLE kernel.role_replicas ADD COLUMN previous_key_used_at timestamptz;
ALTER TABLE kernel.role_replicas ADD CONSTRAINT role_replicas_previous_key_check CHECK ((previous_public_key IS NULL) = (previous_key_version IS NULL) AND (previous_public_key IS NULL OR octet_length(previous_public_key) = 32) AND (previous_key_version IS NULL OR previous_key_version >= 1) AND (previous_key_used_at IS NULL OR previous_public_key IS NOT NULL)) NOT VALID;
ALTER TABLE kernel.role_replicas VALIDATE CONSTRAINT role_replicas_previous_key_check;

COMMENT ON COLUMN kernel.role_replicas.previous_public_key IS 'class=operational; note=the public key before the last rotation, so a use of it is seen: it proves a signature and lets nobody in';
COMMENT ON COLUMN kernel.role_replicas.previous_key_version IS 'class=operational';
COMMENT ON COLUMN kernel.role_replicas.previous_key_used_at IS 'class=operational; note=when a use of the previous key was first seen and recorded, once for each rotation';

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
