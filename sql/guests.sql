-- name: GetGuestInTrip :one
SELECT * FROM external_payers WHERE id = @id AND trip_id = @trip_id;

-- name: SetGuestCode :one
UPDATE external_payers SET guest_code = @guest_code WHERE id = @id RETURNING *;

-- name: GetGuestByCode :one
-- A guest link works only while the trip's owner is active, like public trips and card links.
SELECT g.*
FROM external_payers g
JOIN trips t ON t.id = g.trip_id
JOIN users u ON u.id = t.owner_id
WHERE g.guest_code = @guest_code AND u.account_status = 'active';

-- ─── Guest → account: a guest joins, or the owner merges a guest into someone on the trip ───────────
-- Mirrors the account-to-account steps in participants.sql (Replace). Balances stay the same.

-- name: MoveGuestPayer :exec
UPDATE expenses SET paid_by_user_id = @user_id, paid_by_external_id = NULL, updated_at = now()
WHERE trip_id = @trip_id AND paid_by_external_id = @guest_id;

-- name: MarkGuestSharedByBothCustom :exec
-- Where the guest and the account share one cost, their shares are added together, so the split is
-- no longer even and is kept as custom amounts.
UPDATE expenses e SET split_method = 'custom', updated_at = now()
WHERE e.trip_id = @trip_id
  AND EXISTS (SELECT 1 FROM expense_shares s WHERE s.expense_id = e.id AND s.external_id = @guest_id)
  AND EXISTS (SELECT 1 FROM expense_shares s WHERE s.expense_id = e.id AND s.user_id = @user_id);

-- name: AddGuestSharesSharedByBoth :exec
UPDATE expense_shares t SET amount = t.amount + f.amount
FROM expense_shares f, expenses e
WHERE e.trip_id = @trip_id AND f.expense_id = e.id AND f.external_id = @guest_id
  AND t.expense_id = f.expense_id AND t.user_id = @user_id;

-- name: DeleteGuestSharesSharedByBoth :exec
DELETE FROM expense_shares f USING expenses e
WHERE e.trip_id = @trip_id AND f.expense_id = e.id AND f.external_id = @guest_id
  AND EXISTS (SELECT 1 FROM expense_shares t WHERE t.expense_id = f.expense_id AND t.user_id = @user_id);

-- name: MoveGuestShares :exec
UPDATE expense_shares s SET user_id = @user_id, external_id = NULL
FROM expenses e
WHERE e.trip_id = @trip_id AND s.expense_id = e.id AND s.external_id = @guest_id;

-- name: MoveGuestSettlementsFrom :exec
UPDATE settlements SET from_user_id = @user_id, from_external_id = NULL
WHERE trip_id = @trip_id AND from_external_id = @guest_id;

-- name: MoveGuestSettlementsTo :exec
UPDATE settlements SET to_user_id = @user_id, to_external_id = NULL
WHERE trip_id = @trip_id AND to_external_id = @guest_id;

-- name: DeleteGuest :exec
DELETE FROM external_payers WHERE id = @id;

-- ─── Account → guest: the owner undoes a guest join ─────────────────────────────────────────────────

-- name: MovePayerToGuest :exec
UPDATE expenses SET paid_by_external_id = @guest_id, paid_by_user_id = NULL, updated_at = now()
WHERE trip_id = @trip_id AND paid_by_user_id = @user_id;

-- name: MoveSharesToGuest :exec
UPDATE expense_shares s SET external_id = @guest_id, user_id = NULL
FROM expenses e
WHERE e.trip_id = @trip_id AND s.expense_id = e.id AND s.user_id = @user_id;

-- name: MoveSettlementsFromToGuest :exec
UPDATE settlements SET from_external_id = @guest_id, from_user_id = NULL
WHERE trip_id = @trip_id AND from_user_id = @user_id;

-- name: MoveSettlementsToToGuest :exec
UPDATE settlements SET to_external_id = @guest_id, to_user_id = NULL
WHERE trip_id = @trip_id AND to_user_id = @user_id;

-- name: InsertGuest :one
INSERT INTO external_payers (trip_id, name, contact) VALUES (@trip_id, @name, @contact) RETURNING *;

-- ─── Joins ────────────────────────────────────────────────────────────────────────────────────────

-- name: AcceptParticipant :exec
UPDATE trip_participants SET status = 'accepted', accepted_at = now() WHERE id = @id;

-- name: InsertGuestJoin :one
INSERT INTO guest_joins (trip_id, user_id, name, contact) VALUES (@trip_id, @user_id, @name, @contact) RETURNING *;

-- name: ListGuestJoins :many
SELECT j.id, j.name, j.user_id, u.name AS user_name, j.created_at
FROM guest_joins j JOIN users u ON u.id = j.user_id
WHERE j.trip_id = @trip_id AND j.undone_at IS NULL
ORDER BY j.created_at DESC;

-- name: GetOpenGuestJoin :one
SELECT * FROM guest_joins WHERE id = @id AND trip_id = @trip_id AND undone_at IS NULL;

-- name: MarkGuestJoinUndone :exec
UPDATE guest_joins SET undone_at = now() WHERE id = @id;

-- name: LockGuestByCode :one
-- Joining locks the guest first, so two people tapping one link at once can't both take it over.
SELECT * FROM external_payers WHERE id = @id AND guest_code = @guest_code FOR UPDATE;

-- name: LockGuestInTrip :one
SELECT * FROM external_payers WHERE id = @id AND trip_id = @trip_id FOR UPDATE;

-- name: GetPendingEmailInvite :one
-- An invitation by email that hasn't been accepted yet (user_id is set only on accepting).
SELECT * FROM trip_participants
WHERE trip_id = @trip_id AND user_id IS NULL AND status = 'pending' AND lower(invited_email) = lower(@email)
ORDER BY created_at
LIMIT 1;

-- name: ClaimParticipant :exec
UPDATE trip_participants SET user_id = @user_id, status = 'accepted', accepted_at = now() WHERE id = @id;
