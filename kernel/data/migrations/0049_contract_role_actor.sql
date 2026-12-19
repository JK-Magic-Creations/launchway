-- The ledger learns the replica of a role server as an actor and as a way in (role), so what a replica did in an Organization's
-- ledger names it. It also holds the check of the key a replica left, which an older build that writes the replicas could not satisfy
-- if it were added before the rollout.
--
-- The constraints are replaced, not added to: the new ones allow every value the old ones did and one more, so every row already
-- there holds them. The file is a contract because it drops the old constraints; no build that runs while it is applied relies on
-- their being narrower.

ALTER TABLE kernel.record_entries DROP CONSTRAINT record_entries_actor_kind_check;
ALTER TABLE kernel.record_entries DROP CONSTRAINT record_entries_via_check;
ALTER TABLE kernel.record_entries ADD CONSTRAINT record_entries_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role')) NOT VALID;
ALTER TABLE kernel.record_entries ADD CONSTRAINT record_entries_via_check CHECK (via IN ('session', 'token', 'oauth', 'mcp', 'station', 'console', 'job', 'cell', 'role')) NOT VALID;
ALTER TABLE kernel.record_entries VALIDATE CONSTRAINT record_entries_actor_kind_check;
ALTER TABLE kernel.record_entries VALIDATE CONSTRAINT record_entries_via_check;

ALTER TABLE kernel.role_replicas ADD CONSTRAINT role_replicas_previous_key_check CHECK ((previous_public_key IS NULL) = (previous_key_version IS NULL) AND (previous_public_key IS NULL OR octet_length(previous_public_key) = 32) AND (previous_key_version IS NULL OR previous_key_version >= 1) AND (previous_key_used_at IS NULL OR previous_public_key IS NOT NULL)) NOT VALID;
ALTER TABLE kernel.role_replicas VALIDATE CONSTRAINT role_replicas_previous_key_check;
