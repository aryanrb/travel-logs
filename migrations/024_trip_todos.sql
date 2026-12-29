-- A trip's shared to-do list: things to sort out before or during the trip, each with an optional
-- person doing it and a due date. "Permits: Ram".
CREATE TABLE trip_todos (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    trip_id     uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    title       text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
    assignee_id uuid REFERENCES users(id) ON DELETE SET NULL,
    due_date    date,
    done_at     timestamptz,
    done_by     uuid REFERENCES users(id) ON DELETE SET NULL,
    created_by  uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX trip_todos_trip_idx ON trip_todos(trip_id);

---- create above / drop below ----

DROP TABLE trip_todos;
