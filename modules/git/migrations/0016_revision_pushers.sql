-- Who pushed the head of a revision that somebody else made, by opening or reopening the pull request. Empty is not known, or the actor.
ALTER TABLE git.pull_revisions ADD COLUMN pusher_kind text;
ALTER TABLE git.pull_revisions ADD COLUMN pusher uuid;

COMMENT ON COLUMN git.pull_revisions.pusher_kind IS 'class=operational; note=what the pusher is, empty when the actor pushed or it is not known who did';
COMMENT ON COLUMN git.pull_revisions.pusher IS 'class=operational; note=the id of the principal that pushed the head before the actor opened or reopened the pull request, never a name';

-- An older build writes neither column, so no row it adds is refused; the next file proves the rows that are there.
ALTER TABLE git.pull_revisions ADD CONSTRAINT pull_revisions_pusher_kind_check
    CHECK (pusher_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key', 'item')) NOT VALID;
