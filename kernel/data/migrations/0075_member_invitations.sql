-- The invitations by which a member brings another person into the Organization: a role, the name the inviter typed, and a link whose
-- secret the row keeps only as a sealed SHA-256. Several are open at once, unlike the first Owner's (kernel.invitations), of which an
-- Organization has one. A row is there while its link may still work, and for a while after its time, so that the page can say it ran
-- out: it goes when the link is used or withdrawn, when a new link takes its place, and when the member who made it leaves or is given a
-- role that could not have made it. What happened to it is in the Organization's ledger.
--
-- The table is new, so this file waits for nobody. The files after it change the members, and lock nothing else.
CREATE TABLE kernel.member_invitations (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    role text NOT NULL,
    name_sealed bytea NOT NULL,
    verifier_sealed bytea NOT NULL,
    invited_by uuid NOT NULL,
    attempts int4 NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT member_invitations_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT member_invitations_role_check CHECK (role IN ('owner', 'viewer')),
    CONSTRAINT member_invitations_attempts_check CHECK (attempts >= 0),
    CONSTRAINT member_invitations_name_sealed_check CHECK (octet_length(name_sealed) >= 62 AND get_byte(name_sealed, 0) = 1),
    CONSTRAINT member_invitations_verifier_sealed_check CHECK (octet_length(verifier_sealed) >= 62 AND get_byte(verifier_sealed, 0) = 1)
);

CREATE INDEX member_invitations_org_id_invited_by_idx ON kernel.member_invitations (org_id, invited_by);

SELECT kernel.wall('kernel.member_invitations');

COMMENT ON TABLE kernel.member_invitations IS 'class=secret; about=the invitations by which members bring other people into their Organization';
COMMENT ON COLUMN kernel.member_invitations.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.member_invitations.id IS 'class=operational';
COMMENT ON COLUMN kernel.member_invitations.role IS 'class=operational';
COMMENT ON COLUMN kernel.member_invitations.name_sealed IS 'class=personal; enc=sealed; purpose=telling the open invitations of an Organization apart, and the name the new member starts with; retention=row-lifetime; note=what the inviter typed';
COMMENT ON COLUMN kernel.member_invitations.verifier_sealed IS 'class=secret; enc=sealed; purpose=checking the secret of an invitation link; retention=row-lifetime; note=the SHA-256 of the secret, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN kernel.member_invitations.invited_by IS 'class=operational; note=the member who made the invitation, a random id';
COMMENT ON COLUMN kernel.member_invitations.attempts IS 'class=operational; note=the wrong tries of the link from every address together';
COMMENT ON COLUMN kernel.member_invitations.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.member_invitations.expires_at IS 'class=operational';
