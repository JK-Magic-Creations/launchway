-- The echoes a Station repeats: each is queued for a pool's Stations, finished or canceled by the module's own routes, and kept with
-- its state, its result code and when it ended, never its message. The table follows the conventions of ping.echoes: org_id first,
-- the key is (org_id, id), and the wall is put on it in the file that makes it.
CREATE TABLE ping.station_echoes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    pool_id uuid NOT NULL,
    state text NOT NULL DEFAULT 'queued',
    result_code text,
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    CONSTRAINT station_echoes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT station_echoes_state_check CHECK (state IN ('queued', 'done', 'failed', 'canceled')),
    CONSTRAINT station_echoes_result_code_check CHECK (result_code IS NULL OR length(result_code) BETWEEN 1 AND 64),
    CONSTRAINT station_echoes_finished_check CHECK ((state = 'queued') = (finished_at IS NULL))
);

SELECT kernel.wall('ping.station_echoes');

COMMENT ON TABLE ping.station_echoes IS 'class=operational; about=the echoes an Organization queued for the Stations of a pool, with how each ended';
COMMENT ON COLUMN ping.station_echoes.org_id IS 'class=operational';
COMMENT ON COLUMN ping.station_echoes.id IS 'class=operational';
COMMENT ON COLUMN ping.station_echoes.pool_id IS 'class=operational';
COMMENT ON COLUMN ping.station_echoes.state IS 'class=operational; note=queued until a Station finishes it or it is canceled';
COMMENT ON COLUMN ping.station_echoes.result_code IS 'class=operational; note=the result code the Station reported, never text it read';
COMMENT ON COLUMN ping.station_echoes.created_at IS 'class=operational';
COMMENT ON COLUMN ping.station_echoes.finished_at IS 'class=operational';
