-- name: GetPool :one
SELECT * FROM trip_pools WHERE trip_id = @trip_id;

-- name: UpsertPool :one
INSERT INTO trip_pools (trip_id, collector_id, per_person, due_date)
VALUES (@trip_id, @collector_id, @per_person, @due_date)
ON CONFLICT (trip_id) DO UPDATE SET
    collector_id = EXCLUDED.collector_id,
    per_person = EXCLUDED.per_person,
    due_date = EXCLUDED.due_date,
    -- The QR belongs to the collector: a new collector starts without one.
    payment_qr = CASE WHEN trip_pools.collector_id = EXCLUDED.collector_id THEN trip_pools.payment_qr END,
    updated_at = now()
RETURNING *;

-- name: SetPoolPaymentQR :exec
UPDATE trip_pools SET payment_qr = @payment_qr, updated_at = now() WHERE trip_id = @trip_id;

-- name: DeletePool :exec
DELETE FROM trip_pools WHERE trip_id = @trip_id;

-- name: PoolCollected :one
-- Sum of completed contributions into the pool.
SELECT COALESCE(SUM(amount), 0)::bigint
FROM settlements WHERE trip_id = @trip_id AND kind = 'contribution' AND status = 'completed';

-- name: PoolSpent :one
-- Sum of expenses paid from the pool.
SELECT COALESCE(SUM(amount), 0)::bigint
FROM expenses WHERE trip_id = @trip_id AND from_pool = true;

-- name: ConfirmSettlement :exec
UPDATE settlements SET status = 'completed' WHERE id = @id;

-- name: SetSettlementStatus :execrows
-- Changes status only from the expected one, so a stale request can't undo a newer answer.
UPDATE settlements SET status = @to_status WHERE id = @id AND status = @from_status;

-- name: PoolPayers :many
-- Everyone asked to pay into the pool: accepted members who share costs, the
-- owner unless only organising, never the collector; with what's confirmed and
-- what's still waiting for the collector to confirm.
SELECT m.user_id::uuid AS user_id,
    COALESCE((SELECT SUM(s.amount) FROM settlements s
        WHERE s.trip_id = tp.trip_id AND s.kind = 'contribution' AND s.status = 'completed'
          AND s.from_user_id = m.user_id AND s.to_user_id = tp.collector_id), 0)::bigint AS paid,
    COALESCE((SELECT SUM(s.amount) FROM settlements s
        WHERE s.trip_id = tp.trip_id AND s.kind = 'contribution' AND s.status = 'pending'
          AND s.from_user_id = m.user_id AND s.to_user_id = tp.collector_id), 0)::bigint AS pending
FROM trip_pools tp
JOIN LATERAL (
    SELECT p.user_id FROM trip_participants p
    WHERE p.trip_id = tp.trip_id AND p.status = 'accepted' AND p.role <> 'viewer' AND p.user_id IS NOT NULL
    UNION
    SELECT t.owner_id FROM trips t WHERE t.id = tp.trip_id AND t.owner_going
) m ON true
WHERE tp.trip_id = @trip_id AND m.user_id <> tp.collector_id;

-- name: SetPoolReminded :exec
UPDATE trip_pools SET reminded_at = now() WHERE trip_id = @trip_id;
