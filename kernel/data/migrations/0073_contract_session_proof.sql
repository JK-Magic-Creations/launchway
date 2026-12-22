-- The check on a column an older build writes the table of, so it comes after the rollout: how the person of a session proved who they
-- are. NOT VALID, so that no lock is held to read every row; the next file proves it.
ALTER TABLE kernel.person_sessions ADD CONSTRAINT person_sessions_proved_by_check CHECK (proved_by IS NOT NULL AND (proved_by = 'passkey' OR proved_by = 'provider' AND connection_id IS NOT NULL)) NOT VALID;
