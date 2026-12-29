-- Timed reminders: settle-up nudges after a trip, "starts tomorrow", and pool due dates.

-- How many settle-up reminders each person has had for a trip, and when the last went out.
CREATE TABLE settle_reminders (
    trip_id      uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sent         int NOT NULL DEFAULT 1,
    last_sent_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, user_id)
);

-- The start date / due date a reminder was sent for: moving the date sends a fresh one.
ALTER TABLE trips ADD COLUMN start_reminded_for date;
ALTER TABLE trip_pools ADD COLUMN due_reminded_for date;

-- What a money reminder was for, in the trip currency's minor units.
ALTER TABLE notifications ADD COLUMN amount bigint;

---- create above / drop below ----

ALTER TABLE notifications DROP COLUMN amount;
ALTER TABLE trip_pools DROP COLUMN due_reminded_for;
ALTER TABLE trips DROP COLUMN start_reminded_for;
DROP TABLE settle_reminders;
