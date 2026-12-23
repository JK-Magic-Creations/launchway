-- Two tables of Organizations with a key that does not pair their Organizations: a row could refer to another's.
CREATE TABLE fixture.pointed (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    PRIMARY KEY (org_id, id),
    UNIQUE (id)
);
CREATE TABLE fixture.pointing (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pointed_id uuid REFERENCES fixture.pointed (id),
    PRIMARY KEY (org_id, id)
);
SELECT kernel.wall('fixture.pointed');
SELECT kernel.wall('fixture.pointing');
GRANT SELECT, INSERT, UPDATE, DELETE ON fixture.pointed, fixture.pointing TO lw_app;
