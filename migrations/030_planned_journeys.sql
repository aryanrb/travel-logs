-- A journey can be part of the plan (not travelled yet), like a planned activity. Its cost_amount is then
-- only an estimate; it's never split. Planned journeys aren't shown on public trip pages.
ALTER TABLE transportation ADD COLUMN planned boolean NOT NULL DEFAULT false;

---- create above / drop below ----

ALTER TABLE transportation DROP COLUMN planned;
