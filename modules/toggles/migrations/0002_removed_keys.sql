-- The keys of the toggles that were removed, and nothing else about them: an application may still ask for such a key, so making it again
-- is a protected change (modules/toggles/protect.go). A row is made with the removal, is kept when the key is made again, and goes with
-- its Organization.
CREATE TABLE toggles.removed_keys (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    project_id uuid NOT NULL,
    key text NOT NULL,
    CONSTRAINT removed_keys_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT removed_keys_key_check CHECK (key ~ '^[a-z][a-z0-9._-]{0,63}$')
);

CREATE UNIQUE INDEX removed_keys_org_id_project_id_key_key ON toggles.removed_keys (org_id, project_id, key);

SELECT kernel.wall('toggles.removed_keys');

COMMENT ON TABLE toggles.removed_keys IS 'class=operational; about=the keys of the toggles that were removed, so that making one again is a protected change';
COMMENT ON COLUMN toggles.removed_keys.org_id IS 'class=operational';
COMMENT ON COLUMN toggles.removed_keys.id IS 'class=operational';
COMMENT ON COLUMN toggles.removed_keys.project_id IS 'class=operational; note=the Project the removed toggle belonged to';
COMMENT ON COLUMN toggles.removed_keys.key IS 'class=operational; note=the key the removed toggle had';
