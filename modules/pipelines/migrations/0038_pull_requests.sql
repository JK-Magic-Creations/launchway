-- The pull request a Flight is for (docs/architecture/pipelines/delivery.md). The steps check out the change merged with its target, which is the
-- trigger_commit of the Flight, and the definition is read at the tip of the target the merge was made on, or for a proposed one at the pull
-- request's own commit. The Flight itself says pull_request as its event and has the ref the merge is kept under; a server before this one
-- sees a push to a branch of that name.
CREATE TABLE pipelines.flight_pulls (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    flight_id uuid NOT NULL,
    repository_id uuid NOT NULL,
    number int8 NOT NULL,
    head text NOT NULL,
    base text NOT NULL,
    target text NOT NULL,
    test_order int8 NOT NULL,
    is_proposed boolean NOT NULL,
    CONSTRAINT flight_pulls_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT flight_pulls_flight_id_key UNIQUE (org_id, flight_id),
    CONSTRAINT flight_pulls_flight_id_fkey FOREIGN KEY (org_id, flight_id) REFERENCES pipelines.flights (org_id, id) ON DELETE CASCADE ON UPDATE CASCADE,
    CONSTRAINT flight_pulls_number_check CHECK (number > 0),
    CONSTRAINT flight_pulls_head_check CHECK (length(head) IN (40, 64)),
    CONSTRAINT flight_pulls_base_check CHECK (length(base) IN (40, 64)),
    CONSTRAINT flight_pulls_target_check CHECK (octet_length(target) BETWEEN 1 AND 1024)
);

SELECT kernel.wall('pipelines.flight_pulls');

COMMENT ON TABLE pipelines.flight_pulls IS 'class=operational; about=the pull request each Flight of one is for';
COMMENT ON COLUMN pipelines.flight_pulls.org_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_pulls.id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_pulls.flight_id IS 'class=operational';
COMMENT ON COLUMN pipelines.flight_pulls.repository_id IS 'class=operational; note=the hosted repository of the pull request, which stays when the pipeline is linked to another';
COMMENT ON COLUMN pipelines.flight_pulls.number IS 'class=operational; note=the number of the pull request in its repository';
COMMENT ON COLUMN pipelines.flight_pulls.head IS 'class=operational; note=the commit of the pull request that was merged with its target to be tested';
COMMENT ON COLUMN pipelines.flight_pulls.base IS 'class=operational; note=the commit of the target branch it was merged with';
COMMENT ON COLUMN pipelines.flight_pulls.target IS 'class=operational; note=the name of the target branch';
COMMENT ON COLUMN pipelines.flight_pulls.test_order IS 'class=operational; note=which merge to test of the pull request the Flight is of, a later one is higher';
COMMENT ON COLUMN pipelines.flight_pulls.is_proposed IS 'class=operational; note=the definition is the one the pull request brings and not that of the target branch, so nothing rests on how the Flight ends';
