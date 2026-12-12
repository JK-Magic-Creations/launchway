CREATE TABLE probe.t (
    a int CHECK (a > 0),
    b int CHECK (b > a),
    CHECK (a < 100)
);
