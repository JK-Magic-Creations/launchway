-- name: DumpTable :one
-- Every row of a table the transaction can see, as one JSON text in a fixed order. The wall suite runs it bound to an
-- Organization to learn what that Organization holds, and unbound to prove it holds nothing. The table is a name found in the
-- catalogue, quoted by format(%I), so the statement is one fixed text and the name can only be an identifier.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t::text), ''[]''::jsonb)::text AS dump FROM %I.%I AS t', @schema_name::text, @table_name::text),
    false, true, '')::text AS document;
