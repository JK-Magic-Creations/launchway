-- The reads of the trail are ordered by the ledger's recording time now; the indexes ordered by id serve none of them.
DROP INDEX kernel.record_entries_target_id_idx;
DROP INDEX kernel.record_entries_actor_ref_idx;
DROP INDEX kernel.record_entries_topic_idx;
