-- name: GetCardLinkByTrip :one
SELECT * FROM trip_card_links WHERE trip_id = @trip_id;

-- name: InsertCardLink :one
INSERT INTO trip_card_links (trip_id, code, created_by)
VALUES (@trip_id, @code, @created_by)
ON CONFLICT (trip_id) DO NOTHING
RETURNING *;

-- name: GetCardLinkByCode :one
SELECT * FROM trip_card_links WHERE code = @code;

-- name: DeleteCardLink :exec
DELETE FROM trip_card_links WHERE trip_id = @trip_id;
