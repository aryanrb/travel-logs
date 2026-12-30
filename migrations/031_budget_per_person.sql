-- A trip's budget can be entered per person: the group figure is then the amount × who's on the trip,
-- so it grows as people join. The amounts stay where they are; this says how to read them.
ALTER TABLE trips ADD COLUMN budget_per_person boolean NOT NULL DEFAULT false;

---- create above / drop below ----

ALTER TABLE trips DROP COLUMN budget_per_person;
