-- The push mirrors of a repository, in two tables, the settings a person gives and the state of the copying that the module keeps: places outside this server (a repository on another Git host) that every accepted push to the
-- repository is copied to. A mirror holds where to push (target_url, never a credential), a reference to the credential (a store, a
-- key and a field: names, never a value; the value is resolved only on a Station of the pool, which also does the push), the refs to
-- copy and the state of the copying. state 'idle' means the target has what the repository has, 'due' that it has not and the next
-- push is waiting (for next_due_at, which a failure moves out by a backoff), 'queued' that a Station item is out. due_gen counts every
-- change that makes the target out of date and queued_gen is the count the item out now will bring the target to, so a push that
-- arrives while an item is out is never lost: when the item succeeds with due_gen above queued_gen the mirror is due again.
-- A repository has a bounded number of mirrors (the module's MaxMirrors), so the table grows with the repositories and no faster.
CREATE TABLE git.push_mirrors (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    repository_id uuid NOT NULL,
    target_url text NOT NULL,
    credential_store text NOT NULL,
    credential_key text NOT NULL,
    prune_mode text NOT NULL DEFAULT 'off',
    pool_id uuid NOT NULL,
    interval_ms bigint NOT NULL DEFAULT 0,
    refs_filter text[] NOT NULL,
    is_enabled boolean NOT NULL DEFAULT true,
    allow_internal boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT push_mirrors_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT push_mirrors_repository_fkey FOREIGN KEY (org_id, repository_id) REFERENCES git.repositories (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT push_mirrors_interval_check CHECK (interval_ms = 0 OR interval_ms BETWEEN 60000 AND 2592000000),
    CONSTRAINT push_mirrors_target_url_check CHECK (length(target_url) BETWEEN 1 AND 256),
    CONSTRAINT push_mirrors_credential_store_check CHECK (length(credential_store) BETWEEN 1 AND 64),
    CONSTRAINT push_mirrors_credential_key_check CHECK (length(credential_key) BETWEEN 1 AND 256),
    CONSTRAINT push_mirrors_prune_mode_check CHECK (prune_mode IN ('off', 'on', 'on_even_if_all')),
    CONSTRAINT push_mirrors_refs_filter_check CHECK (refs_filter <> '{}')
);

CREATE INDEX push_mirrors_org_id_repository_id_idx ON git.push_mirrors (org_id, repository_id, id);

-- The state of the copying of each mirror, one row for each. It is its own table so the writes of a push (a counter and a time) never
-- rewrite the settings.
CREATE TABLE git.push_mirror_states (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    state text NOT NULL DEFAULT 'due',
    due_gen bigint NOT NULL DEFAULT 1,
    queued_gen bigint NOT NULL DEFAULT 0,
    item_id uuid,
    attempts integer NOT NULL DEFAULT 0,
    next_due_at timestamptz,
    last_success_at timestamptz,
    last_result text NOT NULL DEFAULT '',
    CONSTRAINT push_mirror_states_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT push_mirror_states_mirror_fkey FOREIGN KEY (org_id, id) REFERENCES git.push_mirrors (org_id, id)
        ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT push_mirror_states_state_check CHECK (state IN ('idle', 'due', 'queued', 'no_pool', 'no_source')),
    CONSTRAINT push_mirror_states_attempts_check CHECK (attempts >= 0),
    CONSTRAINT push_mirror_states_last_result_check CHECK (length(last_result) <= 64),
    CONSTRAINT push_mirror_states_queued_check CHECK ((state = 'queued') = (item_id IS NOT NULL))
);

SELECT kernel.wall('git.push_mirrors');
SELECT kernel.wall('git.push_mirror_states');

COMMENT ON TABLE git.push_mirrors IS 'class=operational; about=the places outside this server that every push to a repository is copied to';
COMMENT ON COLUMN git.push_mirrors.org_id IS 'class=operational';
COMMENT ON COLUMN git.push_mirrors.id IS 'class=operational';
COMMENT ON COLUMN git.push_mirrors.repository_id IS 'class=operational';
COMMENT ON COLUMN git.push_mirrors.target_url IS 'class=operational; note=where to push, an https address, never holding a password or token';
COMMENT ON COLUMN git.push_mirrors.credential_store IS 'class=operational; note=the name of the store a Station resolves the credential in, a reference, never a value';
COMMENT ON COLUMN git.push_mirrors.credential_key IS 'class=operational; note=the key in that store, a reference, never a value';
COMMENT ON COLUMN git.push_mirrors.prune_mode IS 'class=operational; note=whether a push takes away the refs the source no longer has: off, on, or on even when that is every ref under a prefix';
COMMENT ON COLUMN git.push_mirrors.pool_id IS 'class=operational; note=the pool of Stations that does the push';
COMMENT ON COLUMN git.push_mirrors.interval_ms IS 'class=operational; note=milliseconds between pushes when nothing was pushed to the repository, zero for none';
COMMENT ON COLUMN git.push_mirrors.refs_filter IS 'class=operational; note=the ref prefixes that are copied';
COMMENT ON COLUMN git.push_mirrors.is_enabled IS 'class=operational';
COMMENT ON COLUMN git.push_mirrors.allow_internal IS 'class=operational; note=whether the address may be a name or a private address inside a network, which a person chose on purpose with a fresh passkey, and the Station must allow the host too';
COMMENT ON COLUMN git.push_mirrors.created_at IS 'class=operational';
COMMENT ON TABLE git.push_mirror_states IS 'class=operational; about=the state of the copying of each push mirror';
COMMENT ON COLUMN git.push_mirror_states.org_id IS 'class=operational';
COMMENT ON COLUMN git.push_mirror_states.id IS 'class=operational';
COMMENT ON COLUMN git.push_mirror_states.state IS 'class=operational';
COMMENT ON COLUMN git.push_mirror_states.due_gen IS 'class=operational; note=counts the changes that make the target out of date';
COMMENT ON COLUMN git.push_mirror_states.queued_gen IS 'class=operational; note=the count the item out now brings the target to';
COMMENT ON COLUMN git.push_mirror_states.item_id IS 'class=operational; note=the Station item that is out, when state is queued';
COMMENT ON COLUMN git.push_mirror_states.attempts IS 'class=operational; note=failed pushes in a row';
COMMENT ON COLUMN git.push_mirror_states.next_due_at IS 'class=operational; note=when the next push may be queued';
COMMENT ON COLUMN git.push_mirror_states.last_success_at IS 'class=operational';
COMMENT ON COLUMN git.push_mirror_states.last_result IS 'class=operational; note=the result code the Station reported for the last push, never a message from the target';
