-- A replica that joined and was not confirmed within a day is removed by the sweep, so a code that leaked leaves nothing behind that
-- waits for a confirmation for ever. The sweep finds them by the time they joined, among the pending ones only.
CREATE INDEX role_replicas_pending_created_at_idx ON kernel.role_replicas (created_at) WHERE state = 'pending';
