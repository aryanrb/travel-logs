-- name: GetUserStatus :one
SELECT is_moderator, suspended_at FROM users WHERE id = $1;

-- name: ListReports :many
SELECT * FROM reports
WHERE status = @status::text
ORDER BY created_at DESC
LIMIT @lim::int;

-- name: GetReport :one
SELECT * FROM reports WHERE id = $1;

-- name: SetReportStatus :execrows
UPDATE reports
SET status = @status::text, handled_by = @handled_by::uuid, handled_at = now()
WHERE id = @id AND status = 'open';

-- name: ActionReportsForSubject :exec
UPDATE reports
SET status = 'actioned', handled_by = @handled_by::uuid, handled_at = now()
WHERE subject_type = @subject_type::text AND subject_id = @subject_id AND status = 'open';

-- name: UnpublishTrip :exec
UPDATE trips SET is_public = false, updated_at = now() WHERE id = $1;

-- name: SetUserSuspended :exec
UPDATE users SET suspended_at = @suspended_at WHERE id = @id;

-- name: ListClosedReports :many
SELECT * FROM reports
WHERE status <> 'open'
ORDER BY COALESCE(handled_at, created_at) DESC
LIMIT @lim::int;
