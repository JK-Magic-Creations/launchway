-- The connection a session came through, so that turning the connection off ends it. Unset for a session a passkey started. The
-- column is no reference: the session is the installation's row and the connection an Organization's.
ALTER TABLE kernel.person_sessions ADD COLUMN connection_id uuid;
COMMENT ON COLUMN kernel.person_sessions.connection_id IS 'class=operational; note=the provider connection the session came through, unset for a session a passkey started';

-- How the person of a session last proved who they are. What a provider says is good for this session and never makes what outlives the
-- connection: a passkey and an SSH key are the person's in every Organization, and ask for a passkey's proof. Every session there was
-- before this file, and every one an older build starts, stands on a passkey. A removing file adds the check of the two words.
ALTER TABLE kernel.person_sessions ADD COLUMN proved_by text DEFAULT 'passkey';
COMMENT ON COLUMN kernel.person_sessions.proved_by IS 'class=operational; note=how the person last proved who they are: passkey, or provider for the word of the connection the session came through';
