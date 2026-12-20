-- The lists of Projects selected by their facts, in one statement. The driver names the index of one kind of fact to walk, in the order
-- of the paths of the Projects kept beside each fact; the other filters given are held by a scalar probe of the index of their own kind
-- for each row (which the database cannot turn into a scan of the whole kind), so a list pages by (path, id) at the cost of the page,
-- whatever the Organization holds. A filter not given is switched off by its flag, and a branch of another driver reads nothing. The
-- driver is chosen by the caller from how many Projects each filter selects (list_drivers.go). A probe is skipped for the filter the
-- driver walks, which it holds already; for the Product and the owner the caller does so by sending the flag as false.
-- The walk is bounded by a budget: it looks at no more than scan_limit entries of the index, whatever they match, so filters whose
-- intersection is empty or sparse cost the budget and no more. Every entry looked at is probed (matched says whether it passed); the
-- statement returns the matches and, after them, the last entry looked at (is_last), whether it matched or not, with how many entries
-- were looked at (scanned): a page that is short because the budget ran out ends at that entry, and the caller resumes after it.
-- Every path is kept as bytes (bytea), as the kernel keeps its own, so the keyset after a path means the same everywhere and no
-- collation of the database can order two copies differently.

-- name: ListBy :many
SELECT u.project_id, u.path, u.matched, u.scanned FROM (
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT f0.id AS project_id, f0.path FROM inventory.project_facts f0 WHERE f0.org_id = @org_id AND f0.product_id = @product_id AND (f0.path, f0.id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'product' ORDER BY f0.path, f0.id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT f0.id AS project_id, f0.path FROM inventory.project_facts f0 WHERE f0.org_id = @org_id AND f0.owner_id = @owner_id AND (f0.path, f0.id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'owner' ORDER BY f0.path, f0.id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT t0.project_id, t0.path FROM inventory.project_tags t0 WHERE t0.org_id = @org_id AND t0.tag = @tag::text AND (t0.path, t0.project_id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'tag' ORDER BY t0.path, t0.project_id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT s0.project_id, s0.path FROM inventory.stars s0 WHERE s0.org_id = @org_id AND s0.member_id = @member_id AND (s0.path, s0.project_id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'star' ORDER BY s0.path, s0.project_id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT i0.subject_id AS project_id, i0.path FROM inventory.identifiers i0 WHERE i0.org_id = @org_id AND i0.scheme_id = @scheme_id AND i0.value = @identifier_value AND i0.level = 'project' AND (i0.path, i0.subject_id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'identifier' ORDER BY i0.path, i0.subject_id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT v0.subject_id AS project_id, v0.path FROM inventory.field_values v0 WHERE v0.org_id = @org_id AND v0.definition_id = @definition_id AND v0.value = @field_value AND (v0.path, v0.subject_id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'field' ORDER BY v0.path, v0.subject_id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
  UNION ALL
  (SELECT w.project_id, w.path, w.matched, w.scanned FROM (
  SELECT d.project_id, d.path,
  (true
  AND (NOT @has_product::bool AND NOT @has_owner::bool OR ((SELECT 1 FROM inventory.project_facts f WHERE f.org_id = @org_id AND f.id = d.project_id
       AND (NOT @has_product::bool OR f.product_id = @product_id) AND (NOT @has_owner::bool OR f.owner_id = @owner_id) LIMIT 1) IS NOT NULL))
  AND (@tag::text = '' OR @driver::text = 'tag' OR ((SELECT 1 FROM inventory.project_tags t WHERE t.org_id = @org_id AND t.tag = @tag::text AND t.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @starred::bool OR @driver::text = 'star' OR ((SELECT 1 FROM inventory.stars s WHERE s.org_id = @org_id AND s.member_id = @member_id AND s.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_identifier::bool OR @driver::text = 'identifier' OR ((SELECT 1 FROM inventory.identifiers i WHERE i.org_id = @org_id AND i.scheme_id = @scheme_id AND i.value = @identifier_value AND i.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (NOT @has_field::bool OR @driver::text = 'field' OR ((SELECT 1 FROM inventory.field_values v WHERE v.org_id = @org_id AND v.definition_id = @definition_id AND v.value = @field_value AND v.subject_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term1::text = '' OR @driver::text = 'term' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term1::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term2::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term2::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  AND (@term3::text = '' OR ((SELECT 1 FROM inventory.search_terms w WHERE w.org_id = @org_id AND w.term = @term3::text AND w.project_id = d.project_id LIMIT 1) IS NOT NULL))
  )::bool AS matched,
  (row_number() OVER (ORDER BY d.path, d.project_id))::int AS scanned,
  (lead(d.project_id) OVER (ORDER BY d.path, d.project_id) IS NULL) AS is_last
  FROM (SELECT w0.project_id, w0.path FROM inventory.search_terms w0 WHERE w0.org_id = @org_id AND w0.term = @term1::text AND (w0.path, w0.project_id) > (@after_path::bytea, @after_id::uuid) AND @driver::text = 'term' ORDER BY w0.path, w0.project_id LIMIT @scan_limit::int) AS d
  ) AS w WHERE w.matched OR w.is_last
  ORDER BY w.path, w.project_id LIMIT @row_limit::int)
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

-- name: DriverSizes :one
-- How many Projects each filter given selects, each counted up to a bound from the index of its own kind, and -1 for a filter not
-- given: what the caller reads to walk the index of the filter that selects the fewest. At most bound entries are read for each.
-- SEAM(private-projects): when a Project can be private to some members, these counts must be of the Projects the person asking may see.
SELECT
  CASE WHEN @has_star::bool THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.stars x WHERE x.org_id = @org_id::uuid AND x.member_id = @member_id::uuid LIMIT @bound::int) AS c) ELSE -1 END::int8 AS stars,
  CASE WHEN @has_identifier::bool THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.identifiers x WHERE x.org_id = @org_id::uuid AND x.scheme_id = @scheme_id::uuid AND x.value = @identifier_value::text AND x.level = 'project' LIMIT @bound::int) AS c) ELSE -1 END::int8 AS identifiers,
  CASE WHEN @has_field::bool THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.field_values x WHERE x.org_id = @org_id::uuid AND x.definition_id = @definition_id::uuid AND x.value = @field_value::text LIMIT @bound::int) AS c) ELSE -1 END::int8 AS fields,
  CASE WHEN @has_product::bool THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.project_facts x WHERE x.org_id = @org_id::uuid AND x.product_id = @product_id::uuid LIMIT @bound::int) AS c) ELSE -1 END::int8 AS products,
  CASE WHEN @has_owner::bool THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.project_facts x WHERE x.org_id = @org_id::uuid AND x.owner_id = @owner_id::uuid LIMIT @bound::int) AS c) ELSE -1 END::int8 AS owners,
  CASE WHEN @tag::text <> '' THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.project_tags x WHERE x.org_id = @org_id::uuid AND x.tag = @tag::text LIMIT @bound::int) AS c) ELSE -1 END::int8 AS tags,
  CASE WHEN @term1::text <> '' THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.search_terms x WHERE x.org_id = @org_id::uuid AND x.term = @term1::text LIMIT @bound::int) AS c) ELSE -1 END::int8 AS term1,
  CASE WHEN @term2::text <> '' THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.search_terms x WHERE x.org_id = @org_id::uuid AND x.term = @term2::text LIMIT @bound::int) AS c) ELSE -1 END::int8 AS term2,
  CASE WHEN @term3::text <> '' THEN (SELECT count(*) FROM (SELECT 1 FROM inventory.search_terms x WHERE x.org_id = @org_id::uuid AND x.term = @term3::text LIMIT @bound::int) AS c) ELSE -1 END::int8 AS term3;
