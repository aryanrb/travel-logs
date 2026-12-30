-- Guests (people on a trip without an account) can get a private link showing what they owe and the plan.
-- One random code per guest, made when someone first sends the link; the owner can replace it.
ALTER TABLE external_payers ADD COLUMN guest_code text UNIQUE;

-- A guest who signed in and took over their spot, so the owner can see it and undo it.
CREATE TABLE guest_joins (
    id         uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    trip_id    uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name       text NOT NULL,
    contact    text,
    created_at timestamptz NOT NULL DEFAULT now(),
    undone_at  timestamptz
);
CREATE INDEX guest_joins_trip_idx ON guest_joins(trip_id);

---- create above / drop below ----

DROP TABLE guest_joins;
ALTER TABLE external_payers DROP COLUMN guest_code;
