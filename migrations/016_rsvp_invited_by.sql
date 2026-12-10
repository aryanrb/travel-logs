-- Who shared the invite link someone replied through, when it was a collaborator.
ALTER TABLE rsvps ADD COLUMN invited_by uuid REFERENCES users(id) ON DELETE SET NULL;

---- create above / drop below ----

ALTER TABLE rsvps DROP COLUMN invited_by;
