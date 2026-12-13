-- A partitioned table for the test of the scan of the tests: one sealed column, three monthly partitions, and one row whose sealed
-- bytes are not an envelope, in the middle partition only. The scan reads the parent, which reads every partition.
CREATE TABLE probe.parts (
    id int NOT NULL,
    at timestamptz NOT NULL,
    body_sealed bytea,
    CONSTRAINT parts_pkey PRIMARY KEY (id, at)
) PARTITION BY RANGE (at);

CREATE TABLE probe.parts_2027_01 PARTITION OF probe.parts FOR VALUES FROM ('2027-01-01 00:00:00+00') TO ('2027-02-01 00:00:00+00');
CREATE TABLE probe.parts_2027_02 PARTITION OF probe.parts FOR VALUES FROM ('2027-02-01 00:00:00+00') TO ('2027-03-01 00:00:00+00');
CREATE TABLE probe.parts_2027_03 PARTITION OF probe.parts FOR VALUES FROM ('2027-03-01 00:00:00+00') TO ('2027-04-01 00:00:00+00');

INSERT INTO probe.parts (id, at, body_sealed) VALUES
    (1, '2027-01-15 00:00:00+00', '\x01' || decode(repeat('ab', 70), 'hex')),
    (2, '2027-02-15 00:00:00+00', '\x0102'),
    (3, '2027-03-15 00:00:00+00', '\x01' || decode(repeat('ab', 70), 'hex'));

COMMENT ON TABLE probe.parts IS 'class=customer-content; about=a partitioned test table of the scan';
COMMENT ON COLUMN probe.parts.id IS 'class=operational';
COMMENT ON COLUMN probe.parts.at IS 'class=operational';
COMMENT ON COLUMN probe.parts.body_sealed IS 'class=customer-content; enc=sealed; retention=org-lifetime';
