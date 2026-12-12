CREATE TABLE probe.t (
    v int,
    CHECK (v > 0),
    CHECK (v < 100)
);
