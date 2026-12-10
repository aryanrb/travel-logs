-- name: InsertUser :one
INSERT INTO users (email, password_hash, name)
VALUES (@email, @password_hash, @name)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = @email;

-- name: UpsertGoogleUser :one
-- Google sign-in is login-or-signup in one step: a new email creates a user
-- (no password; name/photo seeded from the verified Google profile), an existing
-- email just returns the row untouched (the no-op SET lets RETURNING fire).
INSERT INTO users (email, password_hash, name, photo_url)
VALUES (@email, '', @name, @photo_url)
ON CONFLICT (email) DO UPDATE SET email = EXCLUDED.email
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = @id;

-- name: GetUsersByIDs :many
SELECT id, name, email, photo_url FROM users WHERE id = ANY(@ids::uuid[]);

-- name: UpdateUserProfile :exec
-- PUT /me is a partial update: photo_url/bio change only when the field was sent
-- (@set_photo / @set_bio). An explicit "" arrives as NULL here and clears it; an
-- omitted field leaves the stored value untouched.
UPDATE users SET
    name = @name,
    photo_url = CASE WHEN @set_photo::boolean THEN @photo_url ELSE photo_url END,
    bio = CASE WHEN @set_bio::boolean THEN @bio ELSE bio END
WHERE id = @id;

-- name: SearchUsers :many
-- People to befriend or invite: a name containing @pattern (a LIKE pattern, with
-- wildcards in what was typed already escaped), or exactly @email. Never returns
-- the email itself. Leaves out the searcher and anyone blocked either way.
SELECT u.id, u.name, u.photo_url
FROM users u
WHERE u.id <> @user_id
  AND (u.name ILIKE '%' || @pattern::text || '%' OR lower(u.email) = lower(@email::text))
  AND NOT EXISTS (
      SELECT 1 FROM blocks b
      WHERE (b.blocker_id = @user_id AND b.blocked_id = u.id)
         OR (b.blocker_id = u.id AND b.blocked_id = @user_id)
  )
ORDER BY (lower(u.email) = lower(@email::text)) DESC, (u.name ILIKE @pattern::text || '%') DESC, u.name
LIMIT 20;
