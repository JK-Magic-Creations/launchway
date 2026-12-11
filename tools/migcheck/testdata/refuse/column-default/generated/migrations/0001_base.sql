CREATE TABLE probe.other (org_id uuid NOT NULL, a int, b int GENERATED ALWAYS AS (a + 1) STORED);
