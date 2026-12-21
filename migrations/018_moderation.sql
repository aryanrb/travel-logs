-- Site moderation: a moderator flag, account suspension, and who handled each report.
ALTER TABLE users
    ADD COLUMN is_moderator boolean NOT NULL DEFAULT false,
    ADD COLUMN suspended_at timestamptz;

ALTER TABLE reports
    ADD COLUMN handled_by uuid REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN handled_at timestamptz;

CREATE INDEX reports_open_subject_idx ON reports(subject_type, subject_id) WHERE status = 'open';

---- create above / drop below ----

DROP INDEX reports_open_subject_idx;
ALTER TABLE reports DROP COLUMN handled_at, DROP COLUMN handled_by;
ALTER TABLE users DROP COLUMN suspended_at, DROP COLUMN is_moderator;
