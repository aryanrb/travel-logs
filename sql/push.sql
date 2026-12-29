-- name: UpsertPushSubscription :exec
INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth)
VALUES (@user_id, @endpoint, @p256dh, @auth)
ON CONFLICT (endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth;

-- name: DeletePushSubscription :exec
DELETE FROM push_subscriptions WHERE user_id = @user_id AND endpoint = @endpoint;

-- name: DeletePushSubscriptionByEndpoint :exec
-- The push service says the browser has gone away.
DELETE FROM push_subscriptions WHERE endpoint = @endpoint;

-- name: ListPushSubscriptions :many
SELECT * FROM push_subscriptions WHERE user_id = @user_id;

-- name: PushMuted :one
-- Whether this person has muted phone alerts of this type, or for this trip.
SELECT (EXISTS (SELECT 1 FROM push_muted_types m WHERE m.user_id = sqlc.arg(user_id) AND m.type = sqlc.arg(type)::text)
     OR EXISTS (SELECT 1 FROM push_muted_trips m WHERE m.user_id = sqlc.arg(user_id) AND m.trip_id = sqlc.narg(trip_id)::uuid))::boolean AS muted;

-- name: ListMutedTypes :many
SELECT type FROM push_muted_types WHERE user_id = @user_id ORDER BY type;

-- name: DeleteMutedTypes :exec
DELETE FROM push_muted_types WHERE user_id = @user_id;

-- name: InsertMutedType :exec
INSERT INTO push_muted_types (user_id, type) VALUES (@user_id, @type) ON CONFLICT DO NOTHING;

-- name: ListMutedTrips :many
SELECT t.id, t.title FROM push_muted_trips m JOIN trips t ON t.id = m.trip_id
WHERE m.user_id = @user_id ORDER BY t.title;

-- name: MuteTrip :exec
INSERT INTO push_muted_trips (user_id, trip_id) VALUES (@user_id, @trip_id) ON CONFLICT DO NOTHING;

-- name: UnmuteTrip :exec
DELETE FROM push_muted_trips WHERE user_id = @user_id AND trip_id = @trip_id;

-- name: IsTripMuted :one
SELECT EXISTS (SELECT 1 FROM push_muted_trips WHERE user_id = @user_id AND trip_id = @trip_id)::boolean;
