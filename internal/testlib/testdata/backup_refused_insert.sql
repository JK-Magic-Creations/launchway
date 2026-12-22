SET TRANSACTION READ WRITE;
INSERT INTO kernel.schema_migrations SELECT * FROM kernel.schema_migrations LIMIT 1
