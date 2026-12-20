-- The lists of Projects selected by their facts, in one statement. The driver names the index of one kind of fact to walk, in the order
-- of the paths of the Projects kept beside each fact; the other filters given are held by a scalar probe of the index of their own kind
-- for each row (which the database cannot turn into a scan of the whole kind), so a list pages by (path, id) at the cost of the page,
-- whatever the Organization holds. A filter not given is switched off by its flag, and a branch of another driver reads nothing.

-- name: ListBy :many
SELECT u.project_id, u.path FROM (
  (SELECT d.project_id, d.path FROM (SELECT f0.id AS project_id, f0.path FROM inventory.project_facts f0 WHERE f0.org_id = @org_id AND (f0.path, f0.id) > (@after_path::text, @after_id::uuid)
    AND @driver::text = 'facts') AS d
  WHERE true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  ORDER BY d.path, d.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT d.project_id, d.path FROM (SELECT t0.project_id, t0.path FROM inventory.project_tags t0 WHERE t0.org_id = @org_id AND t0.tag = @tag::text AND (t0.path, t0.project_id) > (@after_path::text, @after_id::uuid)
    AND @driver::text = 'tag') AS d
  WHERE true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  ORDER BY d.path, d.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT d.project_id, d.path FROM (SELECT s0.project_id, s0.path FROM inventory.stars s0 WHERE s0.org_id = @org_id AND s0.member_id = @member_id AND (s0.path, s0.project_id) > (@after_path::text, @after_id::uuid)
    AND @driver::text = 'star') AS d
  WHERE true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  ORDER BY d.path, d.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT d.project_id, d.path FROM (SELECT i0.subject_id AS project_id, i0.path FROM inventory.identifiers i0 WHERE i0.org_id = @org_id AND i0.scheme_id = @scheme_id AND i0.value = @identifier_value AND i0.level = 'project' AND (i0.path, i0.subject_id) > (@after_path::text, @after_id::uuid)
    AND @driver::text = 'identifier') AS d
  WHERE true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  ORDER BY d.path, d.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT d.project_id, d.path FROM (SELECT v0.subject_id AS project_id, v0.path FROM inventory.field_values v0 WHERE v0.org_id = @org_id AND v0.definition_id = @definition_id AND v0.value = @field_value AND (v0.path, v0.subject_id) > (@after_path::text, @after_id::uuid)
    AND @driver::text = 'field') AS d
  WHERE true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  ORDER BY d.path, d.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT d.project_id, d.path FROM (SELECT w0.project_id, w0.path FROM inventory.search_terms w0 WHERE w0.org_id = @org_id AND w0.term = @term1::text AND (w0.path, w0.project_id) > (@after_path::text, @after_id::uuid)
    AND @driver::text = 'term') AS d
  WHERE true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  ORDER BY d.path, d.project_id LIMIT @row_limit::int)
) AS u
ORDER BY u.path, u.project_id
LIMIT @row_limit::int;

-- name: RefreshTagsPath :execrows
-- The path of a Project, written to every row that keeps it.
UPDATE inventory.project_tags SET path = @path WHERE org_id = @org_id AND project_id = @project_id AND path <> @path;

-- name: RefreshStarsPath :execrows
UPDATE inventory.stars SET path = @path WHERE org_id = @org_id AND project_id = @project_id AND path <> @path;

-- name: RefreshIdentifiersPath :execrows
UPDATE inventory.identifiers SET path = @path WHERE org_id = @org_id AND subject_id = @project_id AND level = 'project' AND path <> @path;

-- name: RefreshFieldValuesPath :execrows
UPDATE inventory.field_values SET path = @path WHERE org_id = @org_id AND subject_id = @project_id AND level = 'project' AND path <> @path;

-- name: DeleteTerms :execrows
-- Every search word of a Project.
DELETE FROM inventory.search_terms WHERE org_id = @org_id AND project_id = @project_id;

-- name: InsertTerms :exec
-- The search words of a Project.
INSERT INTO inventory.search_terms (org_id, id, term, project_id, path)
SELECT @org_id, i.id, t.term, @project_id, @path
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, n)
JOIN unnest(@terms::text[]) WITH ORDINALITY AS t (term, n) ON t.n = i.n;

-- name: EraseTerms :execrows
-- A batch of an Organization's search words, for its deletion.
DELETE FROM inventory.search_terms
WHERE inventory.search_terms.org_id = @org_id::uuid AND inventory.search_terms.id IN (
    SELECT w.id FROM inventory.search_terms w WHERE w.org_id = @org_id::uuid ORDER BY w.id LIMIT @batch::int
);
