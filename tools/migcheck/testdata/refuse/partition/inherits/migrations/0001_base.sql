CREATE TABLE probe.base (org_id uuid NOT NULL);

CREATE TABLE probe.child (extra text) INHERITS (probe.base);
