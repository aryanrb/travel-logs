-- name: InsertEntry :one
INSERT INTO timeline_entries (
    trip_id, title, description, entry_date, entry_time, location, lat, lng, created_by, last_modified_by,
    planned, estimated_cost
) VALUES (
    @trip_id, @title, @description, @entry_date, @entry_time, @location, @lat, @lng, @created_by, @created_by,
    @planned, sqlc.narg(estimated_cost)
)
RETURNING *;

-- name: GetEntry :one
SELECT * FROM timeline_entries WHERE id = @id;

-- name: ListEntries :many
SELECT * FROM timeline_entries
WHERE trip_id = @trip_id
ORDER BY entry_date, entry_time NULLS FIRST, created_at;

-- name: UpdateEntry :exec
UPDATE timeline_entries SET
    title = @title,
    description = @description,
    entry_date = @entry_date,
    entry_time = @entry_time,
    location = @location,
    lat = @lat,
    lng = @lng,
    last_modified_by = @last_modified_by,
    -- Plan fields change only when sent together (older clients don't send them).
    planned = CASE WHEN @set_plan::boolean THEN @planned::boolean ELSE planned END,
    estimated_cost = CASE WHEN @set_plan::boolean THEN sqlc.narg(estimated_cost)::bigint ELSE estimated_cost END,
    updated_at = now()
WHERE id = @id;

-- name: DeleteEntry :exec
DELETE FROM timeline_entries WHERE id = @id;
