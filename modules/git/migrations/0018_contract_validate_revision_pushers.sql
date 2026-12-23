-- The CHECK on what a pusher is, added NOT VALID by the previous file, is proven on every row.
ALTER TABLE git.pull_revisions VALIDATE CONSTRAINT pull_revisions_pusher_kind_check;
