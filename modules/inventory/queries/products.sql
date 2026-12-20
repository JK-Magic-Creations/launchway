-- name: CreateProduct :one
-- A new Product.
INSERT INTO inventory.products (org_id, id, name, slug, description, owner_id, importance, source)
VALUES (@org_id, @id, @name, @slug, @description, @owner_id, @importance, @source)
RETURNING *;

-- name: GetProduct :one
SELECT * FROM inventory.products WHERE org_id = @org_id AND id = @id;

-- name: GetProductBySlug :one
SELECT * FROM inventory.products WHERE org_id = @org_id AND slug = @slug;

-- name: LockProduct :one
-- A Product locked for a change: changes of one Product run one after the other.
SELECT * FROM inventory.products WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: ListProducts :many
-- A page of the Products in the order of their slugs, after the slug of the last one seen; state is empty for every Product,
-- active or archived for those.
SELECT * FROM inventory.products
WHERE org_id = @org_id AND slug > @after::text
  AND (@state::text = '' OR is_archived = (@state::text = 'archived'))
ORDER BY slug
LIMIT @page_size::int;

-- name: ProductsByIDs :many
-- The Products named, for the answer that shows the Product of each Project of a page.
SELECT * FROM inventory.products WHERE org_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: UpdateProduct :one
-- The new name, description, owner, importance and archive mark of a Product, at the version that was read; no row when the version moved.
UPDATE inventory.products
SET name = @name, description = @description, owner_id = @owner_id, importance = @importance, source = @source, is_archived = @is_archived,
    version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: CountProducts :one
-- How many Products the Organization has, counted up to a bound.
SELECT count(*) FROM (SELECT 1 FROM inventory.products WHERE org_id = @org_id LIMIT @bound::int) AS counted;

-- name: EraseProducts :execrows
-- A batch of an Organization's Products, for its deletion.
DELETE FROM inventory.products
WHERE inventory.products.org_id = @org_id::uuid AND inventory.products.id IN (
    SELECT p.id FROM inventory.products p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: BeginProductWords :one
-- A rename begins: the count of renames moves, so a job of an older rename stops, and the words are pending when a job will rewrite them.
-- The version does not move, for no fact a person wrote changed.
UPDATE inventory.products SET has_words_pending = @pending, words_gen = words_gen + 1, words_touched_at = now() WHERE org_id = @org_id AND id = @id RETURNING words_gen;

-- name: StepProductWords :one
-- A batch of the job that rewrites words begins, or, with finished, the last one ends. It writes the Product's row, so a rename (which
-- locks the row first) cannot commit between the read of the name and the commit of the batch: the batch waits for it, then finds the
-- count of renames moved and no row, and does nothing. The row it returns is the Product as it reads now. The write marks the progress.
UPDATE inventory.products SET has_words_pending = NOT @finished::bool, words_touched_at = now()
WHERE org_id = @org_id AND id = @id AND words_gen = @gen
RETURNING *;

-- name: PendingProducts :many
-- The Products whose words are still pending, the longest without progress first, with whether that is longer than stale_secs seconds:
-- what the sweep reads to queue a job again that stopped.
SELECT p.id, (p.words_touched_at < now() - make_interval(secs => @stale_secs::float8)) AS is_stale FROM inventory.products p
WHERE p.org_id = @org_id AND p.has_words_pending
ORDER BY p.words_touched_at, p.id
LIMIT @row_limit::int;

-- name: ProductProjectsAfter :many
-- The Projects of a Product after a position, in the order of their paths, at most row_limit: one batch of the job that rewrites words.
SELECT f.id, f.path FROM inventory.project_facts f
WHERE f.org_id = @org_id AND f.product_id = @product_id AND (f.path, f.id) > (@after_path::bytea, @after_id::uuid)
ORDER BY f.path, f.id LIMIT @row_limit::int;
