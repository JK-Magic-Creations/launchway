-- The columns that held a customer's content or a person's data in the clear, in their sealed or referencing form. The old columns stay
-- until the contract file (0012), so that a build that still reads them keeps working during a rollout.
--
-- The name of an Organization is the customer's own content. It moves out of the table of Organizations, which is global and shows
-- across Organizations, into a walled table of its own where it is sealed under the Organization's key with the Organization's id as
-- the row. The address (slug) stays in the clear: it is what lists across Organizations show. The key of an idempotent create request
-- no longer keeps the name, and refers to the principal by a uuid the identity part gives, never by a name or an address. The
-- arguments of a job and the text of its last error are the customer's content too, and are sealed the same way.
CREATE TABLE kernel.organization_profiles (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    name_sealed bytea,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_profiles_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT organization_profiles_id_check CHECK (id = org_id),
    CONSTRAINT organization_profiles_name_sealed_check CHECK (octet_length(name_sealed) >= 62 AND get_byte(name_sealed, 0) = 1)
);

SELECT kernel.wall('kernel.organization_profiles');

ALTER TABLE kernel.organizations ALTER COLUMN name DROP NOT NULL;

ALTER TABLE kernel.organization_create_keys ADD COLUMN principal_ref uuid;
ALTER TABLE kernel.organization_create_keys ALTER COLUMN principal DROP NOT NULL;
ALTER TABLE kernel.organization_create_keys ALTER COLUMN name DROP NOT NULL;

ALTER TABLE kernel.jobs ADD COLUMN payload_sealed bytea;
ALTER TABLE kernel.jobs ADD COLUMN last_error_sealed bytea;
ALTER TABLE kernel.jobs ALTER COLUMN payload DROP NOT NULL;
ALTER TABLE kernel.jobs ADD CONSTRAINT jobs_payload_sealed_check CHECK (octet_length(payload_sealed) >= 62 AND get_byte(payload_sealed, 0) = 1) NOT VALID;
ALTER TABLE kernel.jobs ADD CONSTRAINT jobs_last_error_sealed_check CHECK (octet_length(last_error_sealed) >= 62 AND get_byte(last_error_sealed, 0) = 1) NOT VALID;

COMMENT ON TABLE kernel.organization_profiles IS 'class=customer-content; about=what an Organization says about itself, sealed under its own key';
COMMENT ON COLUMN kernel.organization_profiles.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.organization_profiles.id IS 'class=operational';
COMMENT ON COLUMN kernel.organization_profiles.name_sealed IS 'class=customer-content; enc=sealed; purpose=showing the Organization to its members; retention=org-lifetime; note=the display name the customer chose';
COMMENT ON COLUMN kernel.organization_profiles.updated_at IS 'class=operational';

COMMENT ON TABLE kernel.organization_create_keys IS 'class=personal; about=idempotency keys of requests that create an Organization, kept for a day';
COMMENT ON COLUMN kernel.organization_create_keys.principal_ref IS 'class=personal; enc=ref; purpose=telling one caller from another in a retried request; retention=1d; note=the uuid the identity part gives the caller, never a name or an address';

COMMENT ON TABLE kernel.jobs IS 'class=customer-content; about=background work: what is to run, for which Organization, and how it is going';
COMMENT ON COLUMN kernel.jobs.payload_sealed IS 'class=customer-content; enc=sealed; purpose=giving the handler what it needs to run; retention=row-lifetime; note=sealed under the Organization key with the job id as the row';
COMMENT ON COLUMN kernel.jobs.last_error_sealed IS 'class=customer-content; enc=sealed; purpose=telling an operator why the last run failed; retention=row-lifetime; note=the text of the error of a handler, which may hold the customer content it was working on';
