CREATE TABLE probe.other (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL,
    CONSTRAINT other_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT other_name_check CHECK (length(lower(name)) > 0 AND name || 'x' <> 'y' AND name ~~ 'a%' AND name BETWEEN 'a' AND 'z')
);

CREATE INDEX other_org_id_lower_name_idx ON probe.other (org_id, lower(name)) WHERE name <> '';

SELECT kernel.wall('probe.other');
