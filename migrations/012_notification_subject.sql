-- What a notification is about, so the client can act on it in place: the
-- settlement to confirm, the RSVP to approve, the invitation to accept.
ALTER TABLE notifications ADD COLUMN subject_id uuid;

---- create above / drop below ----

ALTER TABLE notifications DROP COLUMN subject_id;
