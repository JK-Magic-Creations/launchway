-- A token ends early for one more reason: its holder's role changed to one that holds less than the one it had. The check on the
-- reason is replaced by one that names the new reason; it is added unvalidated here and validated by the next file, as the rules for a
-- constraint on a table that has rows say.
ALTER TABLE kernel.tokens DROP CONSTRAINT tokens_revoke_check;
ALTER TABLE kernel.tokens ADD CONSTRAINT tokens_revoke_check CHECK ((revoked_at IS NULL) = (revoke_reason IS NULL) AND (revoke_reason IS NULL OR revoke_reason IN ('revoked', 'holder_disabled', 'replaced', 'role_changed'))) NOT VALID;
