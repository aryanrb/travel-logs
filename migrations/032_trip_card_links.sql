-- A finished trip can be shared as a picture card. A private trip's card lives behind this random code,
-- so the link never reveals the trip. One code per trip; the owner can delete it to turn the link off.
CREATE TABLE trip_card_links (
    trip_id    uuid PRIMARY KEY REFERENCES trips(id) ON DELETE CASCADE,
    code       text NOT NULL UNIQUE,
    created_by uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

---- create above / drop below ----

DROP TABLE trip_card_links;
