-- When the collector last sent pool reminders, so they go at most once a day.
ALTER TABLE trip_pools ADD COLUMN reminded_at timestamptz;

---- create above / drop below ----

ALTER TABLE trip_pools DROP COLUMN reminded_at;
