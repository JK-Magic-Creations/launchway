-- What a pusher is, is one of the kinds of a principal. No build wrote another word; the next file proves the rows that are there.
ALTER TABLE git.pull_revisions ADD CONSTRAINT pull_revisions_pusher_kind_check
    CHECK (pusher_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key', 'item')) NOT VALID;
