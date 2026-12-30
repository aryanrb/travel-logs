-- name: GetGuestInTrip :one
SELECT * FROM external_payers WHERE id = @id AND trip_id = @trip_id;

-- name: SetGuestCode :one
UPDATE external_payers SET guest_code = @guest_code WHERE id = @id RETURNING *;

-- name: GetGuestByCode :one
-- A guest link works only while the trip's owner is active, like public trips and card links.
SELECT g.*
FROM external_payers g
JOIN trips t ON t.id = g.trip_id
JOIN users u ON u.id = t.owner_id
WHERE g.guest_code = @guest_code AND u.account_status = 'active';
