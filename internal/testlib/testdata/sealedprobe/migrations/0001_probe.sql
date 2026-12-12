-- A table for the test of the scan of the tests: one sealed column and one wrapped column, with a row that is right, a row whose
-- sealed bytes are too short to be an envelope, a row whose first byte is not the version, and a row whose wrapped bytes are empty.
CREATE TABLE probe.things (
    id int NOT NULL,
    body_sealed bytea,
    key_wrapped bytea,
    CONSTRAINT things_pkey PRIMARY KEY (id)
);

INSERT INTO probe.things (id, body_sealed, key_wrapped) VALUES
    (1, '\x01' || decode(repeat('ab', 70), 'hex'), '\x0102'),
    (2, '\x0102', '\x0102'),
    (3, '\x02' || decode(repeat('ab', 70), 'hex'), '\x0102'),
    (4, NULL, '\x');

COMMENT ON TABLE probe.things IS 'class=operational; about=a test table of the scan';
COMMENT ON COLUMN probe.things.id IS 'class=operational';
COMMENT ON COLUMN probe.things.body_sealed IS 'class=customer-content; enc=sealed; retention=org-lifetime';
COMMENT ON COLUMN probe.things.key_wrapped IS 'class=secret; enc=wrapped; retention=org-lifetime';
