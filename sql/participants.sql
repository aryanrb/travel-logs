-- name: InsertParticipant :one
INSERT INTO trip_participants (trip_id, user_id, invited_email, role, status, invite_token)
VALUES (@trip_id, @user_id, @invited_email, @role, @status, @invite_token)
RETURNING *;

-- name: GetParticipant :one
SELECT * FROM trip_participants WHERE id = @id;

-- name: GetParticipantByTripUser :one
SELECT * FROM trip_participants WHERE trip_id = @trip_id AND user_id = @user_id;

-- name: GetParticipantByToken :one
SELECT * FROM trip_participants WHERE invite_token = @invite_token;

-- name: ListParticipants :many
SELECT p.*, u.name AS user_name, u.email AS user_email
FROM trip_participants p
LEFT JOIN users u ON u.id = p.user_id
WHERE p.trip_id = @trip_id
ORDER BY p.created_at;

-- name: UpdateParticipantRole :exec
UPDATE trip_participants SET role = @role WHERE id = @id AND trip_id = @trip_id;

-- name: SetParticipantStatus :exec
UPDATE trip_participants SET status = @status WHERE id = @id AND trip_id = @trip_id;

-- name: AcceptInvite :one
UPDATE trip_participants
SET status = 'accepted', user_id = @user_id, accepted_at = now()
WHERE invite_token = @invite_token AND status = 'pending'
RETURNING *;

-- name: UpsertRSVPParticipant :exec
-- RSVP Going/Maybe grants accepted access with the given role, creating or
-- reactivating the (trip, user) participant row.
INSERT INTO trip_participants (trip_id, user_id, role, status, accepted_at)
VALUES (@trip_id, @user_id, @role, 'accepted', now())
ON CONFLICT (trip_id, user_id) WHERE user_id IS NOT NULL
DO UPDATE SET role = EXCLUDED.role, status = 'accepted', accepted_at = now();

-- name: RevokeParticipantByUser :exec
-- Revokes a user's access to a trip (RSVP changed away from Going / reply removed).
UPDATE trip_participants SET status = 'revoked' WHERE trip_id = @trip_id AND user_id = @user_id;

-- name: InviteUserParticipant :one
-- Invites a registered user, or invites them again after they were removed or
-- declined. No row comes back when they're already invited or on the trip.
INSERT INTO trip_participants (trip_id, user_id, role, status, invite_token)
VALUES (@trip_id, @user_id, @role, 'pending', @invite_token)
ON CONFLICT (trip_id, user_id) WHERE user_id IS NOT NULL
DO UPDATE SET role = EXCLUDED.role, status = 'pending', invite_token = EXCLUDED.invite_token,
              accepted_at = NULL, created_at = now()
WHERE trip_participants.status = 'revoked'
RETURNING *;

-- name: ListMyInvites :many
-- Pending invitations addressed to this user, by account or by their email.
SELECT p.id, p.role, p.invite_token, p.created_at,
       t.id AS trip_id, t.title AS trip_title, t.cover_image AS trip_cover_image,
       t.start_date AS trip_start_date, t.end_date AS trip_end_date,
       o.id AS owner_id, o.name AS owner_name, o.photo_url AS owner_photo_url
FROM trip_participants p
JOIN trips t ON t.id = p.trip_id
JOIN users o ON o.id = t.owner_id
WHERE p.status = 'pending'
  AND (p.user_id = @user_id OR (p.user_id IS NULL AND p.invited_email = @email::text))
ORDER BY p.created_at DESC;

-- name: DeleteParticipant :exec
DELETE FROM trip_participants WHERE id = @id;
