-- The inputs of a Flight: what its start gave, and, once its definition was read, the value every declared input has and where it
-- came from. A step reads them from its environment; a repeat of the Flight runs with the same.
ALTER TABLE pipelines.flights ADD COLUMN inputs_given jsonb;
ALTER TABLE pipelines.flights ADD COLUMN inputs jsonb;
COMMENT ON COLUMN pipelines.flights.inputs_given IS 'class=operational; note=the values a start gave for inputs: never a secret, and one shaped like a credential is refused';
COMMENT ON COLUMN pipelines.flights.inputs IS 'class=operational; note=the value each declared input has, with where it came from: never a secret';
