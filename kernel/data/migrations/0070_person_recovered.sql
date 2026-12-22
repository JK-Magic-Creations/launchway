-- When the host last recovered the person. A recovery is for a person who lost control of their sign-in, so an account linked before
-- it signs in no more, in any Organization: a recovery runs in one Organization and cannot reach the links of the others.
ALTER TABLE kernel.people ADD COLUMN recovered_at timestamptz;
COMMENT ON COLUMN kernel.people.recovered_at IS 'class=operational; note=when the person was last recovered with a code of the host: an account linked before then signs in no more';
