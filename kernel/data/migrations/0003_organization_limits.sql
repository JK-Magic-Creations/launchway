-- The limits of an Organization: how much of the shared installation it may use, so one Organization cannot starve
-- another. A limit is a number under a name; a name with no row has its default (kept in the code, with the names).
--
-- Walled, not global. A limit is read in the same transaction as the work it bounds (a quota is checked where the row is
-- written), under the same wall as everything else of the Organization, and one Organization's limits are not another's
-- business. Being walled also means the deletion sweep finds the table in the catalogue and removes the Organization's
-- limits with the rest, with no special case. Setting a limit is the operator's act, through the tenancy part, not a module's.
CREATE TABLE kernel.organization_limits (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    limit_key text NOT NULL,
    amount bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT organization_limits_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT organization_limits_org_id_limit_key_key UNIQUE (org_id, limit_key),
    CONSTRAINT organization_limits_limit_key_check CHECK (limit_key IN ('running_jobs', 'storage_bytes', 'requests_per_minute')),
    CONSTRAINT organization_limits_amount_check CHECK (amount >= 0)
);

SELECT kernel.wall('kernel.organization_limits');
