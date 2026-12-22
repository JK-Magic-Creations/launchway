-- Two tables that refer to each other with checks put off, one of them with ON DELETE RESTRICT, which PostgreSQL checks at once
-- whatever the key says about putting it off: no order empties them.
CREATE TABLE fixture.held_a (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_id uuid,
    PRIMARY KEY (org_id, id)
);
CREATE TABLE fixture.held_b (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_id uuid,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, other_id) REFERENCES fixture.held_a (org_id, id) ON DELETE RESTRICT DEFERRABLE INITIALLY DEFERRED
);
ALTER TABLE fixture.held_a ADD FOREIGN KEY (org_id, other_id) REFERENCES fixture.held_b (org_id, id) DEFERRABLE INITIALLY DEFERRED;
SELECT kernel.wall('fixture.held_a');
SELECT kernel.wall('fixture.held_b');
GRANT SELECT, INSERT, UPDATE, DELETE ON fixture.held_a, fixture.held_b TO lw_app;
