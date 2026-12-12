CREATE TABLE probe.t (
    a int,
    b int,
    CHECK (a > b),
    CHECK (true),
    CHECK (a + b > 0),
    CHECK (a > 0 AND a < 10)
);
