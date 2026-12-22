-- A key of the installation for the servers of one cell to prove to one another who they are (crypt.PurposePeer): it seals
-- nothing, and each server derives from it the certificates it shows and accepts.
ALTER TABLE kernel.directory_keys DROP CONSTRAINT directory_keys_purpose_check;
ALTER TABLE kernel.directory_keys ADD CONSTRAINT directory_keys_purpose_check CHECK (purpose IN ('data', 'index', 'peer'));
