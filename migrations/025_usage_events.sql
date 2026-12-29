-- Product milestones, counted to see which features get used. Deliberately thin: an event name, the
-- trip it happened on and when. No user, no content, no page views. Each milestone is recorded at most
-- once per trip. No foreign key: counts survive a trip being deleted, and only the bare id is kept.
CREATE TABLE usage_events (
    event      text NOT NULL,
    trip_id    uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event, trip_id)
);
CREATE INDEX usage_events_created_idx ON usage_events(created_at);

---- create above / drop below ----

DROP TABLE usage_events;
