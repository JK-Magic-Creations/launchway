-- A growing object that a client uploads in parts keeps, sealed, the state of the running SHA-256 of what it holds, so the kernel (not
-- the module that streams into it) checks the digest the client declares when it commits. The state is written in the statement that
-- appends a part, so it always stands for exactly the bytes the row says are durable. A row with no state has nothing a digest can be
-- checked against; a commit of it is refused. The check on the column follows in the contract file after this one.
ALTER TABLE kernel.blob_growing ADD COLUMN digest_state_sealed bytea;
COMMENT ON COLUMN kernel.blob_growing.digest_state_sealed IS 'class=customer-content; enc=sealed; purpose=checking the digest a client declares for an object it uploads in parts, against the bytes the kernel received; retention=row-lifetime; note=the internal state of a running SHA-256 over the plaintext, which stands for exactly the bytes in plain_size';
