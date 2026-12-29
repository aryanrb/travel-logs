-- name: ListTodos :many
-- Open items first (soonest due, then oldest), then done ones (most recently done first).
SELECT td.*, a.name AS assignee_name, a.photo_url AS assignee_photo_url
FROM trip_todos td
LEFT JOIN users a ON a.id = td.assignee_id
WHERE td.trip_id = @trip_id
ORDER BY (td.done_at IS NOT NULL), td.due_date NULLS LAST, td.created_at, td.done_at DESC;

-- name: GetTodo :one
SELECT * FROM trip_todos WHERE id = @id AND trip_id = @trip_id;

-- name: InsertTodo :one
INSERT INTO trip_todos (trip_id, title, assignee_id, due_date, created_by)
VALUES (@trip_id, @title, sqlc.narg(assignee_id), sqlc.narg(due_date), @created_by)
RETURNING *;

-- name: UpdateTodo :exec
UPDATE trip_todos SET title = @title, assignee_id = sqlc.narg(assignee_id), due_date = sqlc.narg(due_date), updated_at = now()
WHERE id = @id;

-- name: SetTodoDone :exec
UPDATE trip_todos
SET done_at = CASE WHEN @done::boolean THEN COALESCE(done_at, now()) END,
    done_by = CASE WHEN @done::boolean THEN COALESCE(done_by, sqlc.narg(done_by)) END,
    updated_at = now()
WHERE id = @id;

-- name: DeleteTodo :exec
DELETE FROM trip_todos WHERE id = @id;

-- name: IsTripMember :one
-- The owner or an accepted participant with an account: who a to-do can be given to.
SELECT (EXISTS (SELECT 1 FROM trips t WHERE t.id = sqlc.arg(trip_id) AND t.owner_id = sqlc.arg(user_id))
    OR EXISTS (SELECT 1 FROM trip_participants p WHERE p.trip_id = sqlc.arg(trip_id) AND p.user_id = sqlc.arg(user_id) AND p.status = 'accepted'))::boolean AS member;
