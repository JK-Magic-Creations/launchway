-- Each CHECK is true or NULL on a row an older build writes: every column at its default, or NULL without one.
ALTER TABLE x.y ADD COLUMN size int DEFAULT 1, ADD CONSTRAINT c CHECK (size > 0);
ALTER TABLE x.y ADD COLUMN size int, ADD CONSTRAINT c CHECK (size > 0);
ALTER TABLE x.y ADD COLUMN low int, ADD COLUMN high int DEFAULT 9, ADD CONSTRAINT c CHECK (low > 0 OR high > 5);
ALTER TABLE x.y ADD COLUMN size int, ADD CONSTRAINT c CHECK (size IS NULL);
ALTER TABLE x.y ADD COLUMN kind text DEFAULT 'a', ADD CONSTRAINT c CHECK (kind = 'a');
ALTER TABLE x.y ADD COLUMN size int DEFAULT '1'::int4, ADD CONSTRAINT c CHECK (size::int8 >= 1);
ALTER TABLE x.y ADD COLUMN flag bool DEFAULT true, ADD CONSTRAINT c CHECK (flag = true);
