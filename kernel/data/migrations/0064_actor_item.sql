-- The ledger learns the read credential of an item as an actor (a fetch it makes names it). The credential itself is stored nowhere: it is
-- made again from the item and the Organization's key each time it is shown. The list of words is widened as for the deploy key: the new
-- constraint is added NOT VALID here, which no older build's write can fail, because every word it writes is in the new list, and 0065
-- validates it after the rollout.
ALTER TABLE kernel.record_entries DROP CONSTRAINT record_entries_actor_kind_check;
ALTER TABLE kernel.record_entries ADD CONSTRAINT record_entries_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key', 'item')) NOT VALID;
