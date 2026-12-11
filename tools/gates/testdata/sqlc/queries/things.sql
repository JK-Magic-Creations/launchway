-- name: GetThing :one
SELECT * FROM things WHERE id = @id;
