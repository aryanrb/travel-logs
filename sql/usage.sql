-- name: RecordUsage :exec
INSERT INTO usage_events (event, trip_id) VALUES (@event, @trip_id) ON CONFLICT DO NOTHING;

-- name: UsageCounts :many
SELECT event,
       COUNT(*)::bigint AS total,
       COUNT(*) FILTER (WHERE created_at > now() - interval '7 days')::bigint AS last_7_days,
       COUNT(*) FILTER (WHERE created_at > now() - interval '30 days')::bigint AS last_30_days
FROM usage_events GROUP BY event ORDER BY event;

-- name: UsageFollowedBy :one
-- Of the trips that had `first_event`, how many went on to have `then_event`.
SELECT COUNT(*)::bigint FROM usage_events a
WHERE a.event = sqlc.arg(first_event)::text
  AND EXISTS (SELECT 1 FROM usage_events b WHERE b.trip_id = a.trip_id AND b.event = sqlc.arg(then_event)::text);
