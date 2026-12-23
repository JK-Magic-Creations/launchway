-- The CHECK on how a member came to be, widened NOT VALID by the previous file, is proven on every row.
ALTER TABLE kernel.members VALIDATE CONSTRAINT members_origin_check;
