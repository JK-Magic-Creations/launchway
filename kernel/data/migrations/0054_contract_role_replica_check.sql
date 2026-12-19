-- The check of the key a replica left, and of when it moved: the two keys and the time are all set or all unset, the key is 32 bytes, and
-- a use of it was seen only when there is one. An older build writes the replicas without these columns, which are unset, so the check is
-- added here, after the rollout, NOT VALID; 0055 validates it.

ALTER TABLE kernel.role_replicas ADD CONSTRAINT role_replicas_previous_key_check CHECK ((previous_public_key IS NULL) = (previous_key_version IS NULL) AND (previous_public_key IS NULL) = (rotated_at IS NULL) AND (previous_public_key IS NULL OR octet_length(previous_public_key) = 32) AND (previous_key_version IS NULL OR previous_key_version >= 1) AND (previous_key_used_at IS NULL OR previous_public_key IS NOT NULL)) NOT VALID;
