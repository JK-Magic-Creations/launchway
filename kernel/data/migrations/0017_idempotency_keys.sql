-- The idempotency keys of the API: a caller's key names one request, and the table remembers the first answer, so a retry
-- returns it and the work is done once. A row is written by the same transaction as the effect it guards (the key is claimed
-- first, the answer stored last), so a key exists with an answer if and only if the effect was committed; a request that fails
-- leaves no key behind. The key belongs to the caller, named by the uuid the identity part gives it (a key another caller chose
-- is another key), and to the Organization, which is the wall.
--
-- What the request carried and what it was answered are the customer's content: the answer (its body, its ETag and Location)
-- and the fingerprint of the request it was given for are kept together in one value sealed under the Organization's key, with
-- the row's id as the row, and nothing of either is in the clear. Only the status, the operation and the times are.
--
-- Rows expire after a day: an expired row is never replayed, and a claim of the same key takes over its row. Only the purge job of
-- the API part deletes expired rows (a bounded batch per Organization, never inside a request), and the deletion sweep of an
-- Organization removes whatever is left.
CREATE TABLE kernel.idempotency_keys (
    org_id uuid NOT NULL,
    id uuid NOT NULL,
    principal_ref uuid NOT NULL,
    idem_key text NOT NULL,
    operation text NOT NULL,
    status integer NOT NULL DEFAULT 0,
    answer_sealed bytea,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    CONSTRAINT idempotency_keys_pkey PRIMARY KEY (org_id, id),
    CONSTRAINT idempotency_keys_org_id_principal_ref_idem_key_key UNIQUE (org_id, principal_ref, idem_key),
    CONSTRAINT idempotency_keys_idem_key_check CHECK (length(idem_key) BETWEEN 8 AND 128),
    CONSTRAINT idempotency_keys_operation_check CHECK (length(operation) BETWEEN 1 AND 100),
    CONSTRAINT idempotency_keys_status_check CHECK (status = 0 OR status BETWEEN 200 AND 299),
    CONSTRAINT idempotency_keys_answer_sealed_check CHECK (octet_length(answer_sealed) >= 62 AND get_byte(answer_sealed, 0) = 1)
);

CREATE INDEX idempotency_keys_org_id_expires_at_idx ON kernel.idempotency_keys (org_id, expires_at);

SELECT kernel.wall('kernel.idempotency_keys');

COMMENT ON TABLE kernel.idempotency_keys IS 'class=personal; about=the first answer to a request a caller named with a key, kept for a day so a retry gets it';
COMMENT ON COLUMN kernel.idempotency_keys.org_id IS 'class=operational';
COMMENT ON COLUMN kernel.idempotency_keys.id IS 'class=operational';
COMMENT ON COLUMN kernel.idempotency_keys.principal_ref IS 'class=personal; enc=ref; purpose=telling one caller from another in a retried request; retention=1d; note=the uuid the identity part gives the caller, never a name or an address';
COMMENT ON COLUMN kernel.idempotency_keys.idem_key IS 'class=operational; note=a token the caller makes up to name a retry, of letters, digits and four marks, never read as anything else';
COMMENT ON COLUMN kernel.idempotency_keys.operation IS 'class=operational; note=the name of an operation of the API, from the contract';
COMMENT ON COLUMN kernel.idempotency_keys.status IS 'class=operational';
COMMENT ON COLUMN kernel.idempotency_keys.answer_sealed IS 'class=customer-content; enc=sealed; purpose=answering a retried request as the first was answered; retention=1d; note=the fingerprint of the request with the body, ETag and Location of its answer, sealed under the Organization key with the row id as the row';
COMMENT ON COLUMN kernel.idempotency_keys.created_at IS 'class=operational';
COMMENT ON COLUMN kernel.idempotency_keys.expires_at IS 'class=operational';
