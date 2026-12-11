CREATE TABLE probe."Things" (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    CONSTRAINT "Things_pkey" PRIMARY KEY (org_id, id)
);

SELECT kernel.wall('probe."Things"');
