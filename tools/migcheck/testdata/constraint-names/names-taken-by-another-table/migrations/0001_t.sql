CREATE TABLE probe.t (
    v int,
    CONSTRAINT u_v_check CHECK (v > 0)
);
CREATE INDEX u_v_key ON probe.t (v);
CREATE TABLE probe.u (
    v int,
    CHECK (v > 1),
    UNIQUE (v)
);
