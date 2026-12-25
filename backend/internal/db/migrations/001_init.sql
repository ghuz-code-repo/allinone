-- Housing stock: house -> premise; personal accounts (ЛС) point to premises.
CREATE TABLE houses (
    id          bigserial PRIMARY KEY,
    name        text NOT NULL UNIQUE,
    region      text,
    city        text,
    mahalla     text,
    street      text,
    building    text,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE premises (
    id        bigserial PRIMARY KEY,
    house_id  bigint NOT NULL REFERENCES houses(id),
    kind      text NOT NULL DEFAULT 'apartment' CHECK (kind IN ('apartment','storage','parking','commercial')),
    entrance  text,
    floor     int,
    number    text NOT NULL,
    area      numeric(8,2),
    UNIQUE (house_id, kind, number)
);

CREATE TABLE owners (
    id         bigserial PRIMARY KEY,
    full_name  text NOT NULL,
    phone      text,            -- normalized digits 998XXXXXXXXX
    language   text NOT NULL DEFAULT 'uz',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX owners_phone_idx ON owners(phone);

CREATE TABLE premise_owners (
    premise_id bigint NOT NULL REFERENCES premises(id) ON DELETE CASCADE,
    owner_id   bigint NOT NULL REFERENCES owners(id) ON DELETE CASCADE,
    PRIMARY KEY (premise_id, owner_id)
);

CREATE TABLE account_ids (
    id          bigserial PRIMARY KEY,
    premise_id  bigint NOT NULL REFERENCES premises(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('uk','supplier','contract')),
    value       text NOT NULL,
    value_norm  text NOT NULL,
    valid_from  date,
    valid_to    date,
    UNIQUE (kind, value_norm)
);
CREATE INDEX account_ids_norm_idx ON account_ids(value_norm);

-- Residents are Telegram users; a resident may be linked to several premises.
CREATE TABLE tg_users (
    id           bigserial PRIMARY KEY,
    telegram_id  bigint NOT NULL UNIQUE,
    first_name   text,
    username     text,
    phone        text,
    language     text NOT NULL DEFAULT 'uz',
    owner_id     bigint REFERENCES owners(id),
    blocked      boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE resident_premises (
    tg_user_id  bigint NOT NULL REFERENCES tg_users(id) ON DELETE CASCADE,
    premise_id  bigint NOT NULL REFERENCES premises(id) ON DELETE CASCADE,
    verified    boolean NOT NULL DEFAULT false,
    method      text,           -- phone | question | dispatcher
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tg_user_id, premise_id)
);

CREATE TABLE link_attempts (
    id           bigserial PRIMARY KEY,
    tg_user_id   bigint NOT NULL REFERENCES tg_users(id) ON DELETE CASCADE,
    account_input text NOT NULL,
    success      boolean NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX link_attempts_user_idx ON link_attempts(tg_user_id, created_at);

CREATE TABLE verification_requests (
    id            bigserial PRIMARY KEY,
    tg_user_id    bigint NOT NULL REFERENCES tg_users(id) ON DELETE CASCADE,
    premise_id    bigint REFERENCES premises(id),
    account_input text NOT NULL,
    phone         text,
    status        text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected')),
    comment       text,
    resolved_by   bigint,
    created_at    timestamptz NOT NULL DEFAULT now(),
    resolved_at   timestamptz
);

CREATE TABLE staff (
    id             bigserial PRIMARY KEY,
    full_name      text NOT NULL,
    login          text NOT NULL UNIQUE,
    password_hash  text NOT NULL,
    role           text NOT NULL CHECK (role IN ('admin','dispatcher','worker')),
    specialization text,
    phone          text,
    telegram_id    bigint UNIQUE,
    tg_link_code   text UNIQUE,
    language       text NOT NULL DEFAULT 'ru',
    active         boolean NOT NULL DEFAULT true,
    created_at     timestamptz NOT NULL DEFAULT now()
);

-- Problem catalog: a tree of nodes; leaves define priority, SLA and specialization.
CREATE TABLE catalog_nodes (
    id                   bigserial PRIMARY KEY,
    parent_id            bigint REFERENCES catalog_nodes(id),
    title_uz             text NOT NULL,
    title_ru             text NOT NULL,
    hint_uz              text,
    hint_ru              text,
    urgent_question_uz   text,   -- yes/no question; "yes" makes the request an emergency
    urgent_question_ru   text,
    emergency_notice_uz  text,   -- shown before creating the request (e.g. call 104)
    emergency_notice_ru  text,
    priority             text NOT NULL DEFAULT 'normal' CHECK (priority IN ('emergency','urgent','normal','planned')),
    sla_react_min        int NOT NULL DEFAULT 1440,
    sla_resolve_min      int NOT NULL DEFAULT 4320,
    specialization       text,
    requires_photo       boolean NOT NULL DEFAULT false,
    sort                 int NOT NULL DEFAULT 0,
    active               boolean NOT NULL DEFAULT true
);

CREATE TABLE requests (
    id                 bigserial PRIMARY KEY,
    premise_id         bigint NOT NULL REFERENCES premises(id),
    tg_user_id         bigint REFERENCES tg_users(id),
    created_by_staff   bigint REFERENCES staff(id),
    source             text NOT NULL CHECK (source IN ('telegram','phone','staff')),
    catalog_node_id    bigint REFERENCES catalog_nodes(id),
    description        text NOT NULL DEFAULT '',
    language           text NOT NULL DEFAULT 'uz',
    priority           text NOT NULL,
    status             text NOT NULL DEFAULT 'new',
    work_stage         text,
    pause_reason       text,
    paused_at          timestamptz,
    assignee_id        bigint REFERENCES staff(id),
    unverified         boolean NOT NULL DEFAULT false,
    contact_phone      text,
    react_deadline     timestamptz NOT NULL,
    resolve_deadline   timestamptz NOT NULL,
    reacted_at         timestamptz,
    resident_review_at timestamptz,
    closed_at          timestamptz,
    rating             int CHECK (rating BETWEEN 1 AND 5),
    rating_comment     text,
    reopen_count       int NOT NULL DEFAULT 0,
    overdue_notified   boolean NOT NULL DEFAULT false,
    emergency_alerted  boolean NOT NULL DEFAULT false,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX requests_status_idx ON requests(status);
CREATE INDEX requests_assignee_idx ON requests(assignee_id);
CREATE INDEX requests_premise_idx ON requests(premise_id);

CREATE TABLE request_events (
    id           bigserial PRIMARY KEY,
    request_id   bigint NOT NULL REFERENCES requests(id) ON DELETE CASCADE,
    actor_kind   text NOT NULL,  -- resident | staff | system
    actor_id     bigint,
    action       text NOT NULL,
    from_status  text,
    to_status    text,
    comment      text,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX request_events_req_idx ON request_events(request_id);

CREATE TABLE attachments (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    request_id  bigint NOT NULL REFERENCES requests(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('resident','before','after','remark')),
    mime        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX attachments_req_idx ON attachments(request_id);
