-- name: GetUserStatus :one
SELECT is_moderator, account_status FROM users WHERE id = $1;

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

-- name: SetUserRestriction :exec
UPDATE users SET
    account_status = @account_status::text,
    restricted_at = CASE WHEN @account_status::text = 'active' THEN NULL WHEN @account_status::text = 'suspended' AND account_status = 'suspended' THEN restricted_at ELSE now() END,
    restricted_by = CASE WHEN @account_status::text = 'active' THEN NULL ELSE sqlc.narg('restricted_by')::uuid END,
    restriction_reason = CASE WHEN @account_status::text = 'active' THEN NULL ELSE sqlc.narg('restriction_reason')::text END,
    restriction_note = CASE WHEN @account_status::text = 'active' THEN NULL ELSE sqlc.narg('restriction_note')::text END,
    restriction_report_id = CASE WHEN @account_status::text = 'active' THEN NULL ELSE sqlc.narg('restriction_report_id')::uuid END
WHERE id = @id;

-- name: InsertModerationAction :exec
INSERT INTO moderation_actions (user_id, moderator_id, action, reason, note, report_id)
VALUES (@user_id, sqlc.narg('moderator_id'), @action, sqlc.narg('reason'), sqlc.narg('note'), sqlc.narg('report_id'));

-- name: ListModerationActions :many
SELECT * FROM moderation_actions WHERE user_id = $1 ORDER BY created_at DESC;

-- name: AcceptPendingAppeals :execrows
UPDATE appeals
SET status = 'accepted', handled_by = @handled_by::uuid, handled_at = now()
WHERE user_id = @user_id AND status = 'pending';

-- name: InsertAppeal :one
INSERT INTO appeals (user_id, body) VALUES (@user_id, @body) RETURNING *;

-- name: LatestAppealSince :one
SELECT * FROM appeals
WHERE user_id = @user_id AND created_at >= @since::timestamptz
ORDER BY created_at DESC
LIMIT 1;

-- name: GetAppeal :one
SELECT * FROM appeals WHERE id = $1;

-- name: ListPendingAppeals :many
SELECT * FROM appeals WHERE status = 'pending' ORDER BY created_at ASC;

-- name: DecideAppeal :execrows
UPDATE appeals
SET status = @status::text, handled_by = @handled_by::uuid, handled_at = now(), response_note = sqlc.narg('response_note')
WHERE id = @id AND status = 'pending';

-- name: ClosePendingAppeals :exec
UPDATE appeals
SET status = @status::text, handled_by = @handled_by::uuid, handled_at = now()
WHERE user_id = @user_id AND status = 'pending';

-- name: ListClosedReports :many
SELECT * FROM reports
WHERE status <> 'open'
ORDER BY COALESCE(handled_at, created_at) DESC
LIMIT @lim::int;
