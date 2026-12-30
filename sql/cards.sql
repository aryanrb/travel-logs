-- name: GetCardLinkByTrip :one
SELECT * FROM trip_card_links WHERE trip_id = @trip_id;

-- name: InsertCardLink :one
INSERT INTO trip_card_links (trip_id, code, created_by)
VALUES (@trip_id, @code, @created_by)
ON CONFLICT (trip_id) DO NOTHING
RETURNING *;

-- name: GetCardLinkByCode :one
-- A card stops working while its trip's owner is suspended or banned, like their public trips.
SELECT l.* FROM trip_card_links l
JOIN trips t ON t.id = l.trip_id
JOIN users u ON u.id = t.owner_id
WHERE l.code = @code AND u.account_status = 'active';

-- name: DeleteCardLink :exec
DELETE FROM trip_card_links WHERE trip_id = @trip_id;
