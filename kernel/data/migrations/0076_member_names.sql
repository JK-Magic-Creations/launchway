-- The name each member goes by in the Organization. It is the member's in this Organization only: the person has another, or none, in each
-- Organization, and nothing ties two of them. It is kept apart from the member (kernel.members), who stays a random id and a role, and it
-- outlives them: when a member leaves, the row keeps the name and gets the day they left, so that the audit trail can still say who an id
-- was. It goes 365 days after that day, sooner when an Owner asks, and with the Organization.
--
-- The table is new, so this file waits for nobody. It refers to no other table: the row outlives its member, and a reference would lock
-- the members, whom every request reads.
CREATE TABLE kernel.member_names (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name_sealed bytea NOT NULL,
    left_at timestamptz,
    CONSTRAINT member_names_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT member_names_name_sealed_check CHECK (octet_length(name_sealed) >= 62 AND get_byte(name_sealed, 0) = 1)
);

CREATE INDEX member_names_org_id_left_at_idx ON kernel.member_names (org_id, left_at) WHERE left_at IS NOT NULL;

SELECT kernel.wall('kernel.member_names');

COMMENT ON TABLE kernel.member_names IS 'class=personal; about=the name each member of an Organization goes by there, and went by for a while after they left';
COMMENT ON COLUMN kernel.member_names.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.member_names.id IS 'class=operational; note=the id of the member, random and of this Organization only';
COMMENT ON COLUMN kernel.member_names.name_sealed IS 'class=personal; enc=sealed; purpose=the name the members of the Organization know the member by, and who an id in the audit trail was; retention=row-lifetime; note=typed by the inviter or by the member';
COMMENT ON COLUMN kernel.member_names.left_at IS 'class=operational; note=when the member was removed, unset while they are one: the name goes 365 days later';
