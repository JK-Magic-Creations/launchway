CREATE TABLE probe.u (
    id int PRIMARY KEY,
    x int UNIQUE,
    UNIQUE (id, x)
);
CREATE TABLE probe.t (
    a int,
    b int,
    c int REFERENCES probe.u (id),
    PRIMARY KEY (a),
    UNIQUE (a, b),
    FOREIGN KEY (b, c) REFERENCES probe.u (id, x),
    CHECK (c > 0)
);
