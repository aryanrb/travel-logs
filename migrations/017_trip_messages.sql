-- Trip chat: one group conversation per trip, for everyone on it.
-- seq is the only cursor: the order messages reached the server, the poll position and the read
-- position. A deleted message keeps its row (deleted_at) and takes a new seq, so polls see it go.
CREATE TABLE trip_messages (
    id         uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    seq        bigserial NOT NULL UNIQUE,
    trip_id    uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    user_id    uuid REFERENCES users(id) ON DELETE SET NULL,
    kind       text NOT NULL DEFAULT 'text' CHECK (kind IN ('text', 'joined', 'left')),
    body       text NOT NULL DEFAULT '',
    -- From the browser, so a send retried from the offline queue isn't stored twice.
    client_id  uuid,
    -- When it was written on the device, for messages that waited for a connection.
    written_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    UNIQUE (trip_id, client_id),
    CHECK (kind <> 'text' OR deleted_at IS NOT NULL OR char_length(btrim(body)) BETWEEN 1 AND 2000)
);
CREATE INDEX trip_messages_trip_seq_idx ON trip_messages(trip_id, seq);

-- How far each person has read a trip's chat.
CREATE TABLE trip_chat_reads (
    trip_id       uuid NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    last_read_seq bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (trip_id, user_id)
);

-- "Ram joined the trip" / "Ram left the trip", whichever way their access changed:
-- invite accepted, invite-link reply, waitlist promotion, removal, or replying Can't go.
CREATE FUNCTION trip_chat_membership() RETURNS trigger AS $$
BEGIN
    IF NEW.user_id IS NULL THEN
        RETURN NEW;
    END IF;
    IF NEW.status = 'accepted' AND (TG_OP = 'INSERT' OR OLD.status <> 'accepted') THEN
        INSERT INTO trip_messages (trip_id, user_id, kind) VALUES (NEW.trip_id, NEW.user_id, 'joined');
    ELSIF TG_OP = 'UPDATE' AND OLD.status = 'accepted' AND NEW.status <> 'accepted' THEN
        INSERT INTO trip_messages (trip_id, user_id, kind) VALUES (NEW.trip_id, NEW.user_id, 'left');
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trip_participants_chat_membership
    AFTER INSERT OR UPDATE OF status ON trip_participants
    FOR EACH ROW EXECUTE FUNCTION trip_chat_membership();

---- create above / drop below ----

DROP TRIGGER trip_participants_chat_membership ON trip_participants;
DROP FUNCTION trip_chat_membership();
DROP TABLE trip_chat_reads;
DROP TABLE trip_messages;
