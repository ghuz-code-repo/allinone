-- Who may enter and on what grounds: the second step of the staff login, sessions that can be ended,
-- blocked residents and the access journal.

-- Raising the version ends every session of the person (a new password, a lost phone, a dismissal).
-- Sessions issued before this migration carry no version, so all staff sign in again once.
ALTER TABLE staff
    ADD COLUMN session_version int NOT NULL DEFAULT 1,
    ADD COLUMN tg_link_expires timestamptz;
UPDATE staff SET tg_link_code = NULL WHERE tg_link_code IS NOT NULL; -- the old binding links never expired

ALTER TABLE tg_users
    ADD COLUMN blocked_at     timestamptz,
    ADD COLUMN blocked_by     bigint REFERENCES staff(id),
    ADD COLUMN blocked_reason text;

-- The password was right, the code from Telegram is awaited. One login at a time per person.
CREATE TABLE staff_login_codes (
    id         text PRIMARY KEY,                -- random, known only to the browser that entered the password
    staff_id   bigint NOT NULL UNIQUE REFERENCES staff(id) ON DELETE CASCADE,
    code_hash  text,                            -- NULL: the person has not connected Telegram yet
    expires_at timestamptz NOT NULL
);

-- Append-only journal: logins of the staff, access of residents to premises. Failed logins are counted from it.
CREATE TABLE access_log (
    id               bigserial PRIMARY KEY,
    at               timestamptz NOT NULL DEFAULT now(),
    kind             text NOT NULL,
    staff_id         bigint REFERENCES staff(id) ON DELETE SET NULL,      -- whose account
    tg_user_id       bigint REFERENCES tg_users(id) ON DELETE SET NULL,   -- which resident
    premise_id       bigint REFERENCES premises(id) ON DELETE SET NULL,
    actor_staff_id   bigint REFERENCES staff(id) ON DELETE SET NULL,      -- who did it, if not the person themselves
    actor_tg_user_id bigint REFERENCES tg_users(id) ON DELETE SET NULL,
    login            text,
    channel          text,                                                -- web | telegram
    ip               text,
    details          text
);
CREATE INDEX access_log_at ON access_log (at DESC);
CREATE INDEX access_log_login ON access_log (login, channel, id DESC) WHERE login IS NOT NULL;

-- the area question is gone: a phone that does not match is checked by the dispatcher
DELETE FROM text_overrides WHERE key = 'app:questionArea';
