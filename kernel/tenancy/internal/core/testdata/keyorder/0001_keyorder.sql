-- Tables whose names are in the wrong order for their keys: the sweep must follow the keys.

-- Rows of a_parents are referred to by z_children, which comes later by name.
CREATE TABLE fixture.a_parents (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    PRIMARY KEY (org_id, id)
);
CREATE TABLE fixture.z_children (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    parent_id uuid NOT NULL,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, parent_id) REFERENCES fixture.a_parents (org_id, id)
);
-- A tree: a row refers to another of its own table.
CREATE TABLE fixture.trees (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    parent_id uuid,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, parent_id) REFERENCES fixture.trees (org_id, id)
);
-- Two tables that refer to each other, with checks put off to the end of the transaction.
CREATE TABLE fixture.loop_a (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_id uuid,
    PRIMARY KEY (org_id, id)
);
CREATE TABLE fixture.loop_b (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    other_id uuid,
    PRIMARY KEY (org_id, id),
    FOREIGN KEY (org_id, other_id) REFERENCES fixture.loop_a (org_id, id) DEFERRABLE INITIALLY DEFERRED
);
ALTER TABLE fixture.loop_a ADD FOREIGN KEY (org_id, other_id) REFERENCES fixture.loop_b (org_id, id) DEFERRABLE INITIALLY DEFERRED;

SELECT kernel.wall('fixture.a_parents');
SELECT kernel.wall('fixture.z_children');
SELECT kernel.wall('fixture.trees');
SELECT kernel.wall('fixture.loop_a');
SELECT kernel.wall('fixture.loop_b');
GRANT SELECT, INSERT, UPDATE, DELETE ON fixture.a_parents, fixture.z_children, fixture.trees, fixture.loop_a, fixture.loop_b TO lw_app;
