SELECT format('%I.%I', cn.nspname, c.relname), format('%I.%I', pn.nspname, p.relname), a.attname::text, b.attname::text
FROM pg_constraint k
JOIN pg_class c ON c.oid = k.conrelid
JOIN pg_namespace cn ON cn.oid = c.relnamespace
JOIN pg_class p ON p.oid = k.confrelid
JOIN pg_namespace pn ON pn.oid = p.relnamespace
CROSS JOIN LATERAL unnest(k.conkey, k.confkey) AS u(child, parent)
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = u.child
JOIN pg_attribute b ON b.attrelid = p.oid AND b.attnum = u.parent
WHERE k.contype = 'f' AND k.conparentid = 0 AND a.attname <> 'org_id'
