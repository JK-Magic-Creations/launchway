-- The ledger learns the replica of a role server as an actor and as a way in (role), so what a replica did in an Organization's
-- ledger names it.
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
