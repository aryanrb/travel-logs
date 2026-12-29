-- Phone-alert settings. A muted type or trip still gets its in-app notification; only the push is skipped.
CREATE TABLE push_muted_types (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type    text NOT NULL,
    PRIMARY KEY (user_id, type)
);
CREATE TABLE push_muted_trips (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    trip_id uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, trip_id)
);

---- create above / drop below ----

DROP TABLE push_muted_trips;
DROP TABLE push_muted_types;
