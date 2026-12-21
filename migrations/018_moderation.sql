-- Site moderation: a moderator flag, account status, moderation history, appeals, and who handled each report.
ALTER TABLE users
    ADD COLUMN is_moderator boolean NOT NULL DEFAULT false,
    ADD COLUMN account_status text NOT NULL DEFAULT 'active' CHECK (account_status IN ('active', 'suspended', 'banned')),
    ADD COLUMN restricted_at timestamptz,
    ADD COLUMN restricted_by uuid REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN restriction_reason text CHECK (restriction_reason IN ('spam', 'harassment', 'inappropriate', 'misleading', 'other')),
    ADD COLUMN restriction_note text,
    ADD COLUMN restriction_report_id uuid REFERENCES reports(id) ON DELETE SET NULL;

ALTER TABLE reports
    ADD COLUMN handled_by uuid REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN handled_at timestamptz;

CREATE INDEX reports_open_subject_idx ON reports(subject_type, subject_id) WHERE status = 'open';

CREATE TABLE moderation_actions (
    id           uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    moderator_id uuid REFERENCES users(id) ON DELETE SET NULL,
    action       text NOT NULL CHECK (action IN ('suspended', 'banned', 'lifted', 'unbanned', 'appeal_rejected', 'appeal_accepted')),
    reason       text,
    note         text,
    report_id    uuid REFERENCES reports(id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX moderation_actions_user_idx ON moderation_actions(user_id, created_at DESC);

CREATE TABLE appeals (
    id            uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    body          text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
    status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected', 'closed')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    handled_by    uuid REFERENCES users(id) ON DELETE SET NULL,
    handled_at    timestamptz,
    response_note text
);

CREATE UNIQUE INDEX appeals_one_pending_idx ON appeals(user_id) WHERE status = 'pending';

---- create above / drop below ----

DROP TABLE appeals;
DROP TABLE moderation_actions;
DROP INDEX reports_open_subject_idx;
ALTER TABLE reports DROP COLUMN handled_at, DROP COLUMN handled_by;
ALTER TABLE users
    DROP COLUMN restriction_report_id,
    DROP COLUMN restriction_note,
    DROP COLUMN restriction_reason,
    DROP COLUMN restricted_by,
    DROP COLUMN restricted_at,
    DROP COLUMN account_status,
    DROP COLUMN is_moderator;
