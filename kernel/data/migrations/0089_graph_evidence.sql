-- The evidence of the software graph: which source says that a node or an edge is, and where it saw it. A node or an edge of a kind
-- that is evidenced holds while any evidence of it does, so two sources that say the same thing never fight: each adds and takes
-- away only its own rows, and the span of the graph begins with the first and ends with the last.
--
-- A scope is everything one source says about one thing (the manifests of one repository, say). The source says it in pages, in the
-- order of the evidence, as runs: a run has the number of the push it looked at, and a run older than the newest is refused. A page
-- replaces exactly its range of the scope, so nothing is marked and an unchanged scan writes no evidence.
--
-- graph_subjects counts the evidence of each node and edge; its row is what two scopes that say the same thing wait on each other
-- for, so no advisory lock is taken.
CREATE TABLE kernel.graph_scopes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    writer text NOT NULL,
    source text NOT NULL,
    about_kind_name text NOT NULL,
    about_key text NOT NULL,
    about_id uuid NOT NULL,
    run_number bigint NOT NULL,
    run_commit text NOT NULL,
    cursor_rank int2 NOT NULL,
    cursor_subject uuid NOT NULL,
    cursor_file_id uuid NOT NULL,
    is_running bool NOT NULL,
    is_closed bool NOT NULL,
    row_count bigint NOT NULL,
    byte_count bigint NOT NULL,
    done_number bigint NOT NULL,
    done_commit text NOT NULL,
    done_at timestamptz,
    failed_commit text NOT NULL,
    failure text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT graph_scopes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT graph_scopes_writer_check CHECK (length(writer) BETWEEN 2 AND 40),
    CONSTRAINT graph_scopes_source_check CHECK (length(source) BETWEEN 3 AND 80),
    CONSTRAINT graph_scopes_about_check CHECK (length(about_kind_name) BETWEEN 3 AND 80 AND octet_length(about_key) BETWEEN 1 AND 512),
    CONSTRAINT graph_scopes_commit_check CHECK (length(run_commit) <= 100 AND length(done_commit) <= 100 AND length(failed_commit) <= 100),
    CONSTRAINT graph_scopes_failure_check CHECK (length(failure) <= 500)
);

CREATE INDEX graph_scopes_org_id_writer_source_id_idx ON kernel.graph_scopes (org_id, writer, source, id);

-- A removal of a node asks whether a scope about it still says something.
CREATE INDEX graph_scopes_org_id_writer_about_id_idx ON kernel.graph_scopes (org_id, writer, about_id);

-- The open scopes of an Organization are counted against its limit; the closed ones are looked at, the longest left first, to
-- remove those of nodes long gone.
CREATE INDEX graph_scopes_org_id_id_idx ON kernel.graph_scopes (org_id, id) WHERE NOT is_closed AND (is_running OR done_number > 0 OR row_count > 0);
CREATE INDEX graph_scopes_org_id_updated_at_id_idx ON kernel.graph_scopes (org_id, updated_at, id) WHERE row_count = 0;

SELECT kernel.wall('kernel.graph_scopes');

CREATE TABLE kernel.graph_evidence (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    scope_id uuid NOT NULL,
    rank int2 NOT NULL,
    subject_id uuid NOT NULL,
    file_id uuid NOT NULL,
    file text NOT NULL,
    kind_name text NOT NULL,
    key text NOT NULL,
    from_key text NOT NULL,
    from_kind_name text NOT NULL,
    to_kind_name text NOT NULL,
    to_key text NOT NULL,
    how text NOT NULL,
    props jsonb NOT NULL DEFAULT '{}',
    size int NOT NULL,
    -- The id is derived from the scope, the thing said and the file, so a row has one primary key however it is found.
    CONSTRAINT graph_evidence_pkey PRIMARY KEY (org_id, id),
    -- The order in which a run goes through a scope: nodes before edges, then by the ids of the thing and of the file.
    CONSTRAINT graph_evidence_org_id_scope_id_rank_subject_id_file_id_key UNIQUE (org_id, scope_id, rank, subject_id, file_id),
    CONSTRAINT graph_evidence_rank_check CHECK (rank IN (0, 1)),
    CONSTRAINT graph_evidence_file_check CHECK (octet_length(file) <= 512),
    CONSTRAINT graph_evidence_how_check CHECK (how IN ('observed', 'declared', 'rule')),
    CONSTRAINT graph_evidence_props_check CHECK (jsonb_typeof(props) = 'object' AND octet_length(props::text) <= 8192)
);

CREATE INDEX graph_evidence_org_id_subject_id_scope_id_idx ON kernel.graph_evidence (org_id, subject_id, scope_id);

SELECT kernel.wall('kernel.graph_evidence');

CREATE TABLE kernel.graph_subjects (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    holds bigint NOT NULL,
    CONSTRAINT graph_subjects_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT graph_subjects_holds_check CHECK (holds >= 0)
);

SELECT kernel.wall('kernel.graph_subjects');

COMMENT ON TABLE kernel.graph_scopes IS 'class=operational; about=what each source of the software graph says about one thing: the run it is at and the last it finished';
COMMENT ON COLUMN kernel.graph_scopes.byte_count IS 'class=operational; note=the bytes of text of the evidence the scope holds';
COMMENT ON COLUMN kernel.graph_scopes.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.writer IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.source IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.about_kind_name IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.about_key IS 'class=operational; note=the stable external name of a thing of the platform';
COMMENT ON COLUMN kernel.graph_scopes.about_id IS 'class=operational; note=the id of the node';
COMMENT ON COLUMN kernel.graph_scopes.run_number IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.run_commit IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.cursor_rank IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.cursor_subject IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.cursor_file_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.is_running IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.is_closed IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.row_count IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.done_number IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.done_commit IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.done_at IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.failed_commit IS 'class=operational';
COMMENT ON COLUMN kernel.graph_scopes.failure IS 'class=operational; note=why the last try of a run failed, bounded, written by the source, which puts no file contents in it';
COMMENT ON COLUMN kernel.graph_scopes.updated_at IS 'class=operational';

COMMENT ON TABLE kernel.graph_evidence IS 'class=operational; about=what says that a node or an edge of the software graph is: which scope, at which file';
COMMENT ON COLUMN kernel.graph_evidence.size IS 'class=operational; note=the bytes of text of the row, counted against the limit of its scope';
COMMENT ON COLUMN kernel.graph_evidence.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.scope_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.rank IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.subject_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.file_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.file IS 'class=operational; note=a path in a repository';
COMMENT ON COLUMN kernel.graph_evidence.kind_name IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.key IS 'class=operational; note=the stable external name of a thing of the platform';
COMMENT ON COLUMN kernel.graph_evidence.from_kind_name IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.from_key IS 'class=operational; note=the stable external name of a thing of the platform';
COMMENT ON COLUMN kernel.graph_evidence.to_kind_name IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.to_key IS 'class=operational; note=the stable external name of a thing of the platform';
COMMENT ON COLUMN kernel.graph_evidence.how IS 'class=operational';
COMMENT ON COLUMN kernel.graph_evidence.props IS 'class=operational; note=only the typed properties the kind declares, bounded';

COMMENT ON TABLE kernel.graph_subjects IS 'class=operational; about=how many pieces of evidence each node and edge of the software graph has';
COMMENT ON COLUMN kernel.graph_subjects.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.graph_subjects.id IS 'class=operational; note=the id of the node or edge';
COMMENT ON COLUMN kernel.graph_subjects.holds IS 'class=operational';
