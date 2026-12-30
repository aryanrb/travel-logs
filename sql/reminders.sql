-- name: TripsToSettle :many
-- Trips that ended before today but not long ago (so old trips aren't nagged about), and aren't archived.
SELECT id, title, currency FROM trips
WHERE archived_at IS NULL AND end_date IS NOT NULL
  AND end_date < sqlc.arg(today)::date AND end_date >= sqlc.arg(today)::date - sqlc.arg(window_days)::int;

-- name: ClaimSettleReminder :execrows
-- Records a settle-up reminder if one is due: none yet, or fewer than max_sent and the last is old enough.
-- 1 row means the caller should send it; 0 means not now.
INSERT INTO settle_reminders (trip_id, user_id) VALUES (sqlc.arg(trip_id), sqlc.arg(user_id))
ON CONFLICT (trip_id, user_id) DO UPDATE SET sent = settle_reminders.sent + 1, last_sent_at = now()
WHERE settle_reminders.sent < sqlc.arg(max_sent)::int
  AND settle_reminders.last_sent_at <= now() - make_interval(days => sqlc.arg(every_days)::int);

-- name: TripsStarting :many
-- Trips starting today or tomorrow that haven't had a reminder for that start date.
SELECT id, title, start_date::date AS start_date, owner_id, owner_going FROM trips
WHERE archived_at IS NULL AND start_date IN (sqlc.arg(today)::date, sqlc.arg(tomorrow)::date)
  AND start_reminded_for IS DISTINCT FROM start_date;

-- name: ClaimTripStartReminder :execrows
UPDATE trips SET start_reminded_for = start_date
WHERE id = sqlc.arg(id) AND start_reminded_for IS DISTINCT FROM start_date;

-- name: TripGoers :many
-- Everyone going: accepted members of any role, and the owner unless only organising.
SELECT p.user_id::uuid AS user_id FROM trip_participants p
WHERE p.trip_id = sqlc.arg(trip_id) AND p.status = 'accepted' AND p.user_id IS NOT NULL
UNION
SELECT t.owner_id FROM trips t WHERE t.id = sqlc.arg(trip_id) AND t.owner_going;

-- name: PoolsDue :many
-- Pools due tomorrow that haven't had a reminder for that due date.
SELECT tp.trip_id, tp.per_person FROM trip_pools tp
JOIN trips t ON t.id = tp.trip_id
WHERE t.archived_at IS NULL AND tp.due_date = sqlc.arg(tomorrow)::date
  AND tp.due_reminded_for IS DISTINCT FROM tp.due_date;

-- name: ClaimPoolDueReminder :execrows
UPDATE trip_pools SET due_reminded_for = due_date
WHERE trip_id = sqlc.arg(trip_id) AND due_reminded_for IS DISTINCT FROM due_date;

-- name: TodosDue :many
-- Open to-dos given to someone, due tomorrow, not yet reminded for that date, on unarchived trips.
SELECT td.id, td.trip_id, td.title, td.assignee_id::uuid AS assignee_id FROM trip_todos td
JOIN trips t ON t.id = td.trip_id
WHERE t.archived_at IS NULL AND td.done_at IS NULL AND td.assignee_id IS NOT NULL
  AND td.due_date = sqlc.arg(tomorrow)::date AND td.due_reminded_for IS DISTINCT FROM td.due_date;

-- name: ClaimTodoDueReminder :execrows
UPDATE trip_todos SET due_reminded_for = due_date
WHERE id = sqlc.arg(id) AND due_reminded_for IS DISTINCT FROM due_date;
