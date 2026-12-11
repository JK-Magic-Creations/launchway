-- name: GetThing :one
SELECT id FROM things WHERE id = @id;
