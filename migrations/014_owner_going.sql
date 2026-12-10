-- Whether the trip's owner is going themselves, or only organising. Owners
-- usually go, so it starts true; the owner counts toward Going and spots.
ALTER TABLE trips ADD COLUMN owner_going boolean NOT NULL DEFAULT true;

---- create above / drop below ----

ALTER TABLE trips DROP COLUMN owner_going;
