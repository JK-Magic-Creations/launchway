-- What a later migration of the kernel does when it makes the next months: one partition of each table that only grows, each walled.
CREATE TABLE kernel.record_entries_2099_01 PARTITION OF kernel.record_entries FOR VALUES FROM ('2099-01-01 00:00:00+00') TO ('2099-02-01 00:00:00+00');
SELECT kernel.wall('kernel.record_entries_2099_01');
CREATE TABLE kernel.record_private_2099_01 PARTITION OF kernel.record_private FOR VALUES FROM ('2099-01-01 00:00:00+00') TO ('2099-02-01 00:00:00+00');
SELECT kernel.wall('kernel.record_private_2099_01');
CREATE TABLE kernel.cell_entries_2099_01 PARTITION OF kernel.cell_entries FOR VALUES FROM ('2099-01-01 00:00:00+00') TO ('2099-02-01 00:00:00+00');
