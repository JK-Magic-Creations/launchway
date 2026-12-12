-- The CHECK on the participants of a deletion, added NOT VALID by the previous file, is proven on every row.
ALTER TABLE kernel.organizations VALIDATE CONSTRAINT organizations_erasers_check;
