-- How far the look at every Organization of the cell has come (kernel/projects): one server of the cell looks, once for each change
-- of the build that does the looking, and keeps here where it is, so a crash goes on from there. A table of the cell: it is about
-- the installation, and names no Organization but the one it has come to.
CREATE TABLE kernel.graph_sweeps (
    id uuid NOT NULL,
    name text NOT NULL,
    build text NOT NULL,
    after_id uuid NOT NULL,
    is_done bool NOT NULL,
    has_failed bool NOT NULL,
    began_at timestamptz NOT NULL,
    seen_at timestamptz NOT NULL,
    CONSTRAINT graph_sweeps_pkey PRIMARY KEY (id),
    CONSTRAINT graph_sweeps_name_key UNIQUE (name),
    CONSTRAINT graph_sweeps_name_check CHECK (length(name) BETWEEN 1 AND 100),
    CONSTRAINT graph_sweeps_build_check CHECK (length(build) BETWEEN 1 AND 100)
);

COMMENT ON TABLE kernel.graph_sweeps IS 'class=operational; about=how far the look at every Organization of the cell, made once for each change of build, has come';
COMMENT ON COLUMN kernel.graph_sweeps.id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_sweeps.name IS 'class=operational';
COMMENT ON COLUMN kernel.graph_sweeps.build IS 'class=operational; note=a digest of the server program that looks';
COMMENT ON COLUMN kernel.graph_sweeps.after_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_sweeps.is_done IS 'class=operational';
COMMENT ON COLUMN kernel.graph_sweeps.has_failed IS 'class=operational';
COMMENT ON COLUMN kernel.graph_sweeps.began_at IS 'class=operational';
COMMENT ON COLUMN kernel.graph_sweeps.seen_at IS 'class=operational';
