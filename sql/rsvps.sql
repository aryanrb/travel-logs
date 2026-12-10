-- name: GetRSVP :one
SELECT * FROM rsvps WHERE id = @id;

-- name: GetRSVPByTripUser :one
SELECT * FROM rsvps WHERE trip_id = @trip_id AND user_id = @user_id;

-- name: UpsertRSVP :one
-- invited_by is kept once set: whoever first brought someone keeps the credit.
INSERT INTO rsvps (trip_id, user_id, status, chosen, invited_by, replied_at)
VALUES (@trip_id, @user_id, @status, @chosen, sqlc.narg(invited_by), now())
ON CONFLICT (trip_id, user_id) DO UPDATE SET
    status = EXCLUDED.status,
    chosen = EXCLUDED.chosen,
    invited_by = COALESCE(rsvps.invited_by, EXCLUDED.invited_by),
    replied_at = now()
RETURNING *;

-- name: SetRSVPStatus :exec
UPDATE rsvps SET status = @status, replied_at = now() WHERE id = @id;

-- name: DeleteRSVP :exec
DELETE FROM rsvps WHERE id = @id;

-- name: ListRSVPs :many
SELECT r.id, r.user_id, u.name, u.photo_url, r.status, r.replied_at, ib.name AS invited_by_name
FROM rsvps r
JOIN users u ON u.id = r.user_id
LEFT JOIN users ib ON ib.id = r.invited_by
WHERE r.trip_id = @trip_id
ORDER BY r.replied_at;

-- name: CountGoing :one
-- Everyone going, the owner included unless they're only organising.
SELECT (
    (SELECT COUNT(*) FROM rsvps r WHERE r.trip_id = t.id AND r.status = 'going' AND r.user_id <> t.owner_id)
    + CASE WHEN t.owner_going THEN 1 ELSE 0 END
)::int
FROM trips t WHERE t.id = @trip_id;

-- name: RSVPCounts :one
-- Going includes the owner unless they're only organising.
SELECT
    ((SELECT COUNT(*) FROM rsvps r WHERE r.trip_id = t.id AND r.status = 'going' AND r.user_id <> t.owner_id)
        + CASE WHEN t.owner_going THEN 1 ELSE 0 END)::int AS going,
    (SELECT COUNT(*) FROM rsvps r WHERE r.trip_id = t.id AND r.status = 'maybe' AND r.user_id <> t.owner_id)::int AS maybe
FROM trips t WHERE t.id = @trip_id;

-- name: EarliestWaitlisted :one
SELECT * FROM rsvps
WHERE trip_id = @trip_id AND status = 'waitlist'
ORDER BY replied_at, created_at
LIMIT 1;

-- name: GoingPeople :many
-- The owner first when they're going, then everyone else in reply order.
SELECT u.name, u.photo_url
FROM users u
JOIN trips t ON t.id = @trip_id
LEFT JOIN rsvps r ON r.trip_id = t.id AND r.user_id = u.id
WHERE (u.id = t.owner_id AND t.owner_going)
   OR (u.id <> t.owner_id AND r.status = 'going')
ORDER BY (u.id = t.owner_id) DESC, r.replied_at
LIMIT sqlc.arg(lim)::int;

-- name: HeadcountsForTrips :many
-- For trip cards and headers: who's on each trip (accepted participants, plus
-- the owner unless only organising) and, when an invite link is on, its
-- Going/Maybe counts (owner included as for spots) and spot limit.
SELECT
    t.id AS trip_id,
    ((SELECT COUNT(*) FROM trip_participants p WHERE p.trip_id = t.id AND p.status = 'accepted')
        + CASE WHEN t.owner_going THEN 1 ELSE 0 END)::int AS members,
    (l.id IS NOT NULL)::boolean AS has_link,
    ((SELECT COUNT(*) FROM rsvps r WHERE r.trip_id = t.id AND r.status = 'going' AND r.user_id <> t.owner_id)
        + CASE WHEN t.owner_going THEN 1 ELSE 0 END)::int AS going,
    (SELECT COUNT(*) FROM rsvps r WHERE r.trip_id = t.id AND r.status = 'maybe' AND r.user_id <> t.owner_id)::int AS maybe,
    l.spots
FROM trips t
LEFT JOIN invite_links l ON l.trip_id = t.id AND l.active
WHERE t.id = ANY(@ids::uuid[]);
