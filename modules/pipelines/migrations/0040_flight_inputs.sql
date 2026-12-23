-- The inputs of a Flight: what its start gave, and, once its definition was read, the value every declared input has and where it
-- came from. A step reads them from its environment; a repeat of the Flight runs with the same. A table of their own, since few
-- Flights have any.
CREATE TABLE pipelines.flight_inputs (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    given jsonb,
    resolved jsonb,
    CONSTRAINT flight_inputs_pkey PRIMARY KEY (org_id, id),
    -- at most 30 values of 4096 bytes, escaped: far below these
    CONSTRAINT flight_inputs_given_check CHECK (octet_length(given::text) <= 1048576),
    CONSTRAINT flight_inputs_resolved_check CHECK (octet_length(resolved::text) <= 1048576),
    CONSTRAINT flight_inputs_flight_id_fkey FOREIGN KEY (org_id, id) REFERENCES pipelines.flights (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE
);

SELECT kernel.wall('pipelines.flight_inputs');

COMMENT ON TABLE pipelines.flight_inputs IS 'class=operational; about=the inputs of the Flights that have any';
COMMENT ON COLUMN pipelines.flight_inputs.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_inputs.id IS 'class=operational; note=the id of the Flight';
COMMENT ON COLUMN pipelines.flight_inputs.given IS 'class=operational; note=the values a start gave for inputs: never a secret, and one shaped like a credential is refused';
COMMENT ON COLUMN pipelines.flight_inputs.resolved IS 'class=operational; note=the value each declared input has, with where it came from: never a secret';
