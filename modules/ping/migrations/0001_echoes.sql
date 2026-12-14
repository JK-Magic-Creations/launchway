-- The echoes an Organization asked for: when each was made and how long its message was. The message itself is not kept: it is
-- what a caller typed, and the module needs no more than the count and the length to show that a change was made and recorded.
-- The table follows every convention of a module's table: org_id first, the key is (org_id, id), and the wall is put on it in the
-- file that makes it.
CREATE TABLE ping.echoes (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    message_length int4 NOT NULL,
    echoed_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT echoes_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT echoes_message_length_check CHECK (message_length >= 0)
);

SELECT kernel.wall('ping.echoes');

COMMENT ON TABLE ping.echoes IS 'class=operational; about=the echoes an Organization asked the ping module for, without their messages';
COMMENT ON COLUMN ping.echoes.org_id IS 'class=operational';
COMMENT ON COLUMN ping.echoes.id IS 'class=operational';
COMMENT ON COLUMN ping.echoes.message_length IS 'class=operational; note=the length of the message in characters, not the message';
COMMENT ON COLUMN ping.echoes.echoed_at IS 'class=operational';
