-- Budget alerts: tell the group once when spending nears (90%) or passes a budget, the whole trip's or a
-- category's. Keyed by the budget amount, so changing a budget re-arms its alerts.
CREATE TABLE budget_alerts (
    trip_id    uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    scope      text NOT NULL, -- '' for the whole trip, else the category
    level      text NOT NULL CHECK (level IN ('near', 'over')),
    budget     bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (trip_id, scope, level, budget)
);

-- Free-form detail a notification needs for its wording (a budget alert's category).
ALTER TABLE notifications ADD COLUMN detail text;

---- create above / drop below ----

ALTER TABLE notifications DROP COLUMN detail;
DROP TABLE budget_alerts;
