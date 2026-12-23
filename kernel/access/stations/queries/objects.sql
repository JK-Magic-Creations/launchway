-- name: InsertObject :execrows
-- Notes the object a Station writes for an item under a fence: the first part makes it, and a part sent again finds the one made.
INSERT INTO kernel.station_objects (org_id, id, item_id, name, fence, is_growing, lease_token, created_at)
VALUES (@org_id, @id, @item_id, @name, @fence, @is_growing, @lease_token, @now)
ON CONFLICT (org_id, item_id, name, fence) DO NOTHING;

-- name: GetObject :one
-- The object of an item, a name and a fence.
SELECT id, is_growing, lease_token FROM kernel.station_objects
WHERE org_id = @org_id AND item_id = @item_id AND name = @name AND fence = @fence;

-- name: ListObjectsOfFence :many
-- The objects of an item under one fence, in the order of their names: the module reads these, and only these.
SELECT name, id, is_growing FROM kernel.station_objects
WHERE org_id = @org_id AND item_id = @item_id AND fence = @fence ORDER BY name LIMIT @row_limit;

-- name: DeleteObjectsOfItems :execrows
-- Removes the notes of the objects of the items just removed (their ids), so the table does not outlive its items: the work is the size of
-- the batch of items, through the unique key of the table, and not of the table.
DELETE FROM kernel.station_objects WHERE org_id = @org_id AND item_id = ANY(@item_ids::uuid[]);

-- name: ListObjectsOfItem :many
-- Every object an item has, under any fence, oldest fence first: the module lets go of those of the fences it did not accept.
SELECT name, id, fence, is_growing FROM kernel.station_objects
WHERE org_id = @org_id AND item_id = @item_id ORDER BY fence, name LIMIT @row_limit;

-- name: LastFenceWritten :one
-- The newest fence anything was written under for an item, zero when nothing was.
SELECT COALESCE(max(fence), 0)::bigint FROM kernel.station_objects WHERE org_id = @org_id AND item_id = @item_id;
