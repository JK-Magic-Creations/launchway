-- A table with no Organization that refers to the rows of one: emptying an Organization would reach into it.
CREATE TABLE fixture.owned (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    PRIMARY KEY (org_id, id),
    UNIQUE (id)
);
CREATE TABLE fixture.everyones (
    id uuid PRIMARY KEY,
    owned_id uuid REFERENCES fixture.owned (id) ON DELETE CASCADE
);
SELECT kernel.wall('fixture.owned');
GRANT SELECT, INSERT, UPDATE, DELETE ON fixture.owned TO lw_app;
