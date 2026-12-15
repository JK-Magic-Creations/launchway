-- name: SetModuleSetting :exec
UPDATE kernel.module_settings SET value = $2 WHERE org_id = $1;

-- name: ResetEveryModuleSetting :exec
UPDATE kernel.module_settings SET value = '';
