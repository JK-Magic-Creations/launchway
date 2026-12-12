CREATE TABLE probe.t (
    a int,
    b int CHECK (b > 0),
    CHECK (a > b)
);
ALTER TABLE probe.t DROP COLUMN b;
ALTER TABLE probe.t ADD COLUMN b int;
ALTER TABLE probe.t ADD CHECK (b > 1);
ALTER TABLE probe.t ADD CHECK (a > b);
