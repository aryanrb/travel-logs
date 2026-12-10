-- Trip chat: one group conversation per trip, for everyone on it.
-- seq is the only cursor: the order messages reached the server, the poll position and the read
-- position. A deleted message keeps its row (deleted_at) and takes a new seq, so polls see it go.
-- seq is given out by trip_messages_take_seq (below), never by a column default.
CREATE SEQUENCE trip_messages_seq;

CREATE TABLE trip_messages (
    id         uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    seq        bigint NOT NULL UNIQUE,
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

-- A poll asks for "after seq N", so within a trip a message must never become visible after one
-- with a higher seq. Taking a per-trip lock (held to commit) before handing out the next seq makes
-- the trip's saves commit in seq order. Runs for new messages and for deletions (re-sequenced).
CREATE FUNCTION trip_messages_take_seq() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND NOT (OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL) THEN
        RETURN NEW;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('trip_messages:' || NEW.trip_id::text, 0));
    NEW.seq := nextval('trip_messages_seq');
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trip_messages_take_seq
    BEFORE INSERT OR UPDATE OF deleted_at ON trip_messages
    FOR EACH ROW EXECUTE FUNCTION trip_messages_take_seq();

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
DROP TRIGGER trip_messages_take_seq ON trip_messages;
DROP FUNCTION trip_messages_take_seq();
DROP TABLE trip_messages;
DROP SEQUENCE trip_messages_seq;
