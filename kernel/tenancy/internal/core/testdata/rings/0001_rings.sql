-- Two tables that refer to each other with checks that cannot be put off: no order empties them.
CREATE TABLE fixture.ring_a (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_id uuid,
    PRIMARY KEY (org_id, id)
);
CREATE TABLE fixture.ring_b (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_id uuid,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, other_id) REFERENCES fixture.ring_a (org_id, id)
);
ALTER TABLE fixture.ring_a ADD FOREIGN KEY (org_id, other_id) REFERENCES fixture.ring_b (org_id, id);
SELECT kernel.wall('fixture.ring_a');
SELECT kernel.wall('fixture.ring_b');
GRANT SELECT, INSERT, UPDATE, DELETE ON fixture.ring_a, fixture.ring_b TO lw_app;
