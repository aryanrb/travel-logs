-- The due date a to-do's "due tomorrow" reminder was sent for, so it goes once, and again if the date moves.
ALTER TABLE trip_todos ADD COLUMN due_reminded_for date;

---- create above / drop below ----

ALTER TABLE trip_todos DROP COLUMN due_reminded_for;
