-- The refs a pipeline's secrets may be used on: patterns on the full name of a ref (refs/heads/release/*, refs/tags/v*). A secret is
-- usable on the repository's default branch whatever this holds; a Flight at any other ref gets none unless a pattern here names it.
-- None means only the default branch.
ALTER TABLE pipelines.pipelines ADD COLUMN secret_refs text[];

COMMENT ON COLUMN pipelines.pipelines.secret_refs IS 'class=operational; note=patterns on full ref names that a secret of the pipeline may be used on besides the default branch, none for the default branch only';
