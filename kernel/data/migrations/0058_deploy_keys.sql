-- Deploy keys: SSH public keys that belong to an Organization, not to a person, so that a program (a tool that deploys from Git,
-- say) clones over SSH with a key that does not expire and reaches only the repositories it names. A key has an access level, read
-- (the default) or write, an optional end of life, and the SHA256 name of the public key (the fingerprint), which is unique among
-- all SSH keys of the installation, people's and deploy keys alike (the application holds the other half of that rule: it takes a
-- lock on the fingerprint and looks in both tables before it writes). The rows hold the public key only, which is no secret.
-- The table is the installation's, not the Organization's, because a sign-in over SSH finds a key by its fingerprint before it knows
-- any Organization.

CREATE TABLE kernel.deploy_keys (
    id uuid NOT NULL,
    organization_id uuid NOT NULL,
    name text NOT NULL,
    key_type text NOT NULL,
    key_sha256 text NOT NULL,
    public_key text NOT NULL,
    allow_write boolean NOT NULL DEFAULT false,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,
    last_used_at timestamptz,
    CONSTRAINT deploy_keys_pkey PRIMARY KEY (id),
    CONSTRAINT deploy_keys_key_sha256_key UNIQUE (key_sha256),
    CONSTRAINT deploy_keys_name_check CHECK (length(name) BETWEEN 1 AND 60),
    CONSTRAINT deploy_keys_key_type_check CHECK (key_type IN ('ssh-ed25519', 'ecdsa-sha2-nistp256', 'ecdsa-sha2-nistp384', 'ecdsa-sha2-nistp521', 'ssh-rsa', 'sk-ssh-ed25519@openssh.com', 'sk-ecdsa-sha2-nistp256@openssh.com')),
    CONSTRAINT deploy_keys_key_sha256_check CHECK (key_sha256 ~ '^SHA256:[A-Za-z0-9+/]{43}$'),
    CONSTRAINT deploy_keys_public_key_check CHECK (length(public_key) BETWEEN 32 AND 4096)
);

CREATE INDEX deploy_keys_organization_id_idx ON kernel.deploy_keys (organization_id, created_at, id);

-- The repositories a deploy key may reach, by their ids: a rename changes no id, so a key keeps its access across one. A repository
-- that is gone is no repository the Git part serves, so an id that names none grants nothing.
CREATE TABLE kernel.deploy_key_repositories (
    key_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    CONSTRAINT deploy_key_repositories_pkey PRIMARY KEY (key_id, repository_id),
    CONSTRAINT deploy_key_repositories_key_id_fkey FOREIGN KEY (key_id) REFERENCES kernel.deploy_keys (id) ON DELETE CASCADE ON UPDATE CASCADE
);

CREATE INDEX deploy_key_repositories_repository_id_idx ON kernel.deploy_key_repositories (repository_id);

COMMENT ON TABLE kernel.deploy_keys IS 'class=operational; about=the SSH public keys of an Organization, by which a program reaches the repositories the key names over SSH';
COMMENT ON COLUMN kernel.deploy_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.deploy_keys.organization_id IS 'class=operational';
COMMENT ON COLUMN kernel.deploy_keys.name IS 'class=operational; note=what the Organization called the key to tell its programs apart, such as the tool that uses it, never a person';
COMMENT ON COLUMN kernel.deploy_keys.key_type IS 'class=operational';
COMMENT ON COLUMN kernel.deploy_keys.key_sha256 IS 'class=public; note=the SHA256 hash that names the key, the fingerprint ssh-keygen shows, of the public key, which is public too, unique among all SSH keys of the installation';
COMMENT ON COLUMN kernel.deploy_keys.public_key IS 'class=public; note=the public key in the OpenSSH format';
COMMENT ON COLUMN kernel.deploy_keys.allow_write IS 'class=operational; note=whether the key may push as well as fetch, which it may not unless that was asked for';
COMMENT ON COLUMN kernel.deploy_keys.created_by IS 'class=operational; note=the member of the Organization who added the key, a random id';
COMMENT ON COLUMN kernel.deploy_keys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.deploy_keys.expires_at IS 'class=operational; note=when the key stops signing in, unset for a key that does not expire';
COMMENT ON COLUMN kernel.deploy_keys.last_used_at IS 'class=operational; note=when the key last signed in, kept to the hour';
COMMENT ON TABLE kernel.deploy_key_repositories IS 'class=operational; about=the repositories each deploy key may reach, by id';
COMMENT ON COLUMN kernel.deploy_key_repositories.key_id IS 'class=operational';
COMMENT ON COLUMN kernel.deploy_key_repositories.repository_id IS 'class=operational';

-- The ledger learns the deploy key as an actor (a push it makes names it). The list of words is widened: the old constraint is
-- dropped and one that lists every word it did and one more is added NOT VALID, in this file, which no older build's write can fail,
-- because every word it writes is in the new list. 0060 validates it, after the rollout.
ALTER TABLE kernel.record_entries DROP CONSTRAINT record_entries_actor_kind_check;
ALTER TABLE kernel.record_entries ADD CONSTRAINT record_entries_actor_kind_check CHECK (actor_kind IN ('person', 'service', 'station', 'agent', 'system', 'operator', 'vendor', 'role', 'deploy_key')) NOT VALID;
