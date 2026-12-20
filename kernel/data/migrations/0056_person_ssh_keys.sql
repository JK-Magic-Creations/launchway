-- SSH public keys of the people, for Git over SSH. A key belongs to one person, installation-wide: its SHA256 name (the fingerprint) is unique among all
-- keys, so a key that signs in is one person's, whichever Organization it is then used in. The row holds the public key only, which
-- is no secret; the private half never leaves the person's computer.

CREATE TABLE kernel.person_ssh_keys (
    id uuid NOT NULL,
    person_id uuid NOT NULL,
    name text NOT NULL,
    key_type text NOT NULL,
    key_sha256 text NOT NULL,
    public_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    CONSTRAINT person_ssh_keys_pkey PRIMARY KEY (id),
    CONSTRAINT person_ssh_keys_key_sha256_key UNIQUE (key_sha256),
    CONSTRAINT person_ssh_keys_person_id_fkey FOREIGN KEY (person_id) REFERENCES kernel.people (id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT person_ssh_keys_name_check CHECK (length(name) BETWEEN 1 AND 60),
    CONSTRAINT person_ssh_keys_key_type_check CHECK (key_type IN ('ssh-ed25519', 'ecdsa-sha2-nistp256', 'ecdsa-sha2-nistp384', 'ecdsa-sha2-nistp521', 'ssh-rsa', 'sk-ssh-ed25519@openssh.com', 'sk-ecdsa-sha2-nistp256@openssh.com')),
    CONSTRAINT person_ssh_keys_key_sha256_check CHECK (key_sha256 ~ '^SHA256:[A-Za-z0-9+/]{43}$'),
    CONSTRAINT person_ssh_keys_public_key_check CHECK (length(public_key) BETWEEN 32 AND 4096)
);

CREATE INDEX person_ssh_keys_person_id_idx ON kernel.person_ssh_keys (person_id);

COMMENT ON TABLE kernel.person_ssh_keys IS 'class=operational; about=the SSH public keys of the people, by which a person reaches Git over SSH';
COMMENT ON COLUMN kernel.person_ssh_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.person_ssh_keys.person_id IS 'class=operational; note=a pseudonymous reference to a person: a random id, never a name or an address: a key, so the classification keeps it operational, and no column joins it to a name or an address';
COMMENT ON COLUMN kernel.person_ssh_keys.name IS 'class=operational; note=what the person called the key to tell their computers apart, such as the computer it is on, and a name for a computer is all it is asked for';
COMMENT ON COLUMN kernel.person_ssh_keys.key_type IS 'class=operational';
COMMENT ON COLUMN kernel.person_ssh_keys.key_sha256 IS 'class=public; note=the SHA256 hash that names the key, the fingerprint ssh-keygen shows, of the public key, which is public too, unique among all keys of the installation';
COMMENT ON COLUMN kernel.person_ssh_keys.public_key IS 'class=public; note=the public key in the OpenSSH format';
COMMENT ON COLUMN kernel.person_ssh_keys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.person_ssh_keys.last_used_at IS 'class=operational; note=when the key last signed in, kept to the hour';
