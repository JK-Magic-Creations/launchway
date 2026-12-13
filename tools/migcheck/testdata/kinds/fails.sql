-- Each CHECK is false on a row an older build writes, or cannot be proved true or NULL.
ALTER TABLE x.y ADD COLUMN size int DEFAULT 0, ADD CONSTRAINT c CHECK (size > 0);
ALTER TABLE x.y ADD COLUMN low int, ADD COLUMN high int DEFAULT 0, ADD CONSTRAINT c CHECK (low > 0 AND high > 5);
ALTER TABLE x.y ADD COLUMN size int DEFAULT 0, ADD CONSTRAINT c CHECK (NOT (size = 0));
ALTER TABLE x.y ADD COLUMN size int, ADD CONSTRAINT c CHECK (size IS NOT NULL);
ALTER TABLE x.y ADD COLUMN kind text DEFAULT 'a', ADD CONSTRAINT c CHECK (kind <> 'a');
ALTER TABLE x.y ADD COLUMN kind text DEFAULT 'a', ADD CONSTRAINT c CHECK (kind < 'b');
ALTER TABLE x.y ADD COLUMN size int DEFAULT 0, ADD CONSTRAINT c CHECK (abs(size) < 10);
ALTER TABLE x.y ADD COLUMN size int DEFAULT 1, ADD CONSTRAINT c CHECK (size > 'a');
