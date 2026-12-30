-- A member can keep their name off the trip's public page (they show as "A traveller"). Others show by
-- first name only; that's decided in code, not stored.
ALTER TABLE trip_participants ADD COLUMN hide_on_public boolean NOT NULL DEFAULT false;

---- create above / drop below ----

ALTER TABLE trip_participants DROP COLUMN hide_on_public;
