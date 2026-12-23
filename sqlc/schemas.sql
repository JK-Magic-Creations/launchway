-- The schemas of the sources, for sqlc only. The migration runner makes the schema of each source itself (a source owns
-- one schema, named after it, and no migration creates it), so sqlc needs them stated here to read the migrations.
CREATE SCHEMA kernel;
CREATE SCHEMA fixture;
CREATE SCHEMA example;
CREATE SCHEMA leaky;
CREATE SCHEMA git;
CREATE SCHEMA ping;
CREATE SCHEMA devices;
CREATE SCHEMA pipelines;
CREATE SCHEMA delivery;
CREATE SCHEMA inventory;
CREATE SCHEMA registry;
CREATE SCHEMA vault;
CREATE SCHEMA toggles;
