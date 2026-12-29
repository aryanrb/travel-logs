-- Planned activities: part of the plan, not yet done. A planned entry may carry an estimated cost,
-- which is never an expense and never touches balances; copying a public trip makes its activities
-- planned, with the source trip's public costs as estimates.
ALTER TABLE timeline_entries
    ADD COLUMN planned boolean NOT NULL DEFAULT false,
    ADD COLUMN estimated_cost bigint CHECK (estimated_cost > 0);

---- create above / drop below ----

ALTER TABLE timeline_entries DROP COLUMN estimated_cost, DROP COLUMN planned;
