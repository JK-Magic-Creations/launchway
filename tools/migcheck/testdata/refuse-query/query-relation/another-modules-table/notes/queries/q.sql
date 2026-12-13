-- name: A :exec
UPDATE billing.invoices SET paid = true WHERE org_id = @org_id;
