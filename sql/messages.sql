-- name: InsertChatMessage :one
-- No row comes back when this client_id was already sent (see GetChatMessageByClientID).
INSERT INTO trip_messages (trip_id, user_id, body, client_id, written_at)
VALUES (@trip_id, @user_id, @body, sqlc.narg(client_id), sqlc.narg(written_at))
ON CONFLICT (trip_id, client_id) DO NOTHING
RETURNING *;

-- name: GetChatMessageByClientID :one
SELECT * FROM trip_messages WHERE trip_id = @trip_id AND client_id = @client_id;

-- name: GetChatMessage :one
SELECT * FROM trip_messages WHERE id = @id;

-- name: ListChatLatest :many
-- Newest first; the service puts them back in order.
SELECT m.*, u.name AS user_name, u.photo_url AS user_photo_url
FROM trip_messages m
LEFT JOIN users u ON u.id = m.user_id
WHERE m.trip_id = @trip_id AND m.deleted_at IS NULL
ORDER BY m.seq DESC
LIMIT sqlc.arg(lim)::int;

-- name: ListChatBefore :many
SELECT m.*, u.name AS user_name, u.photo_url AS user_photo_url
FROM trip_messages m
LEFT JOIN users u ON u.id = m.user_id
WHERE m.trip_id = @trip_id AND m.deleted_at IS NULL AND m.seq < @before
ORDER BY m.seq DESC
LIMIT sqlc.arg(lim)::int;

-- name: ListChatAfter :many
-- The poll: everything since `after`, deleted messages included so open chats drop them.
SELECT m.*, u.name AS user_name, u.photo_url AS user_photo_url
FROM trip_messages m
LEFT JOIN users u ON u.id = m.user_id
WHERE m.trip_id = @trip_id AND m.seq > @after
ORDER BY m.seq
LIMIT 500;

-- name: ChatHasBefore :one
SELECT EXISTS (
    SELECT 1 FROM trip_messages WHERE trip_id = @trip_id AND deleted_at IS NULL AND seq < @before
)::boolean;

-- name: SoftDeleteChatMessage :exec
-- The trip_messages_take_seq trigger gives it a new seq, so open chats' polls drop it.
UPDATE trip_messages SET deleted_at = now(), body = '' WHERE id = @id;

-- name: MarkChatRead :exec
INSERT INTO trip_chat_reads (trip_id, user_id, last_read_seq)
VALUES (@trip_id, @user_id, @seq)
ON CONFLICT (trip_id, user_id) DO UPDATE SET
    last_read_seq = GREATEST(trip_chat_reads.last_read_seq, EXCLUDED.last_read_seq);

-- name: ChatUnread :one
-- Others' messages since you last read; joined/left lines don't count.
SELECT COUNT(*)::int FROM trip_messages m
WHERE m.trip_id = @trip_id
  AND m.kind = 'text'
  AND m.deleted_at IS NULL
  AND m.user_id IS DISTINCT FROM @user_id::uuid
  AND m.seq > COALESCE((SELECT r.last_read_seq FROM trip_chat_reads r WHERE r.trip_id = @trip_id AND r.user_id = @user_id::uuid), 0);
