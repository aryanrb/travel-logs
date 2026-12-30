-- Web push: each browser a person turned phone alerts on in. The endpoint is the push service's URL
-- for that browser, so it identifies the device; a browser that signs in as someone else moves over.
CREATE TABLE push_subscriptions (
    id         uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    endpoint   text NOT NULL UNIQUE,
    p256dh     text NOT NULL,
    auth       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX push_subscriptions_user_idx ON push_subscriptions(user_id);

---- create above / drop below ----

DROP TABLE push_subscriptions;
