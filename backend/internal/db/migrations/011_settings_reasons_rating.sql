-- System settings, editable reasons, bot/app text overrides, low-rating feedback.

-- Settings edited by the admin in the cabinet. value holds only the fields the admin changed;
-- the code supplies defaults for the rest.
CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES staff(id)
);

-- Reasons offered as one-tap choices:
--   pause      — worker pauses the job; pauses_sla stops the deadline while paused (not the company's fault)
--   decline    — worker refuses an assignment
--   cancel     — dispatcher cancels or rejects a request; the resident sees the reason
--   low_rating — resident rated 1–2 stars; reopens sends the request back to work
CREATE TABLE reasons (
    id         bigserial PRIMARY KEY,
    kind       text NOT NULL CHECK (kind IN ('pause','decline','cancel','low_rating')),
    code       text NOT NULL,
    title_uz   text NOT NULL,
    title_ru   text NOT NULL,
    active     boolean NOT NULL DEFAULT true,
    sort       int NOT NULL DEFAULT 100,
    pauses_sla boolean NOT NULL DEFAULT false,
    reopens    boolean NOT NULL DEFAULT false,
    builtin    boolean NOT NULL DEFAULT false,
    UNIQUE (kind, code)
);

INSERT INTO reasons (kind, code, title_uz, title_ru, sort, pauses_sla, reopens, builtin) VALUES
 ('pause', 'no_access',       'Xonadonga kirish imkoni yo‘q',  'Нет доступа в помещение',          10, true,  false, true),
 ('pause', 'need_material',   'Material kerak',                'Нужен материал',                   20, false, false, true),
 ('pause', 'need_specialist', 'Boshqa mutaxassis kerak',       'Нужен другой специалист',          30, false, false, true),
 ('pause', 'need_contractor', 'Pudratchi yoki ta’minotchi kerak', 'Нужен подрядчик или поставщик', 40, true,  false, true),
 ('pause', 'approval',        'Rahbariyat kelishuvi kerak',    'Нужно согласование руководства',   50, true,  false, true),
 ('pause', 'other',           'Boshqa sabab',                  'Другая причина',                   90, false, false, true),

 ('decline', 'busy',    'Bandman, boshqa ish bor',      'Занят другой заявкой',         10, false, false, true),
 ('decline', 'far',     'Uzoqdaman',                    'Далеко от адреса',             20, false, false, true),
 ('decline', 'profile', 'Mening mutaxassisligim emas',  'Не мой профиль',               30, false, false, true),
 ('decline', 'other',   'Boshqa sabab',                 'Другая причина',               90, false, false, true),

 ('cancel', 'duplicate',     'Takroriy ariza',                                   'Дубль заявки',                                         10, false, false, true),
 ('cancel', 'owner_zone',    'Mulkdor zonasi — pullik xizmat sifatida bajaramiz', 'Зона собственника — можем выполнить как платную услугу', 20, false, false, true),
 ('cancel', 'supplier_zone', 'Resurs ta’minotchisiga savol',                     'Вопрос к поставщику ресурса',                          30, false, false, true),
 ('cancel', 'wrong',         'Xato ariza',                                       'Ошибочная заявка',                                     40, false, false, true),
 ('cancel', 'other',         'Boshqa sabab',                                     'Другое',                                               90, false, false, true),

 ('low_rating', 'not_fixed', 'Muammo hal bo‘lmadi',     'Проблема не решена',           10, false, true,  true),
 ('low_rating', 'late',      'Kech qolishdi',            'Долго / опоздали',             20, false, false, true),
 ('low_rating', 'dirty',     'Keyin tozalashmadi',       'Не убрали за собой',           30, false, false, true),
 ('low_rating', 'rude',      'Qo‘pol muomala',           'Грубое общение',               40, false, false, true),
 ('low_rating', 'other',     'Boshqa',                   'Другое',                       90, false, false, true);

-- Text overrides for the bot and the resident app: only differences from the texts in the code are stored.
CREATE TABLE text_overrides (
    key        text PRIMARY KEY,          -- "bot:<key>" or "app:<key>"
    uz         text,
    ru         text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES staff(id)
);

-- Why the resident gave 1–2 stars (reason codes of kind low_rating).
ALTER TABLE requests ADD COLUMN rating_reasons text[];
ALTER TABLE requests ADD COLUMN rated_at timestamptz;
UPDATE requests SET rated_at = closed_at WHERE rating IS NOT NULL;
CREATE INDEX requests_rated_idx ON requests (rated_at) WHERE rating IS NOT NULL;

-- Announcements published during quiet hours wait for the morning.
ALTER TABLE incidents ADD COLUMN notify_pending boolean NOT NULL DEFAULT false;

-- Who lives in the premise: the owner (confirmed by the personal account) invites family members and tenants.
-- family sees all requests of the premise, tenant only their own.
ALTER TABLE resident_premises ADD COLUMN role text NOT NULL DEFAULT 'owner' CHECK (role IN ('owner','family','tenant'));
ALTER TABLE resident_premises ADD COLUMN invited_by bigint REFERENCES tg_users(id);

CREATE TABLE premise_invites (
    id          bigserial PRIMARY KEY,
    token       text NOT NULL UNIQUE,
    premise_id  bigint NOT NULL REFERENCES premises(id) ON DELETE CASCADE,
    role        text NOT NULL CHECK (role IN ('family','tenant')),
    created_by  bigint NOT NULL REFERENCES tg_users(id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    used_by     bigint REFERENCES tg_users(id),
    used_at     timestamptz
);
-- an invite opened in the bot before the phone is shared waits here
ALTER TABLE tg_users ADD COLUMN pending_invite text;

-- "As soon as possible" instead of a visit window.
ALTER TABLE requests ADD COLUMN visit_asap boolean NOT NULL DEFAULT false;

-- Whom a request was assigned to (for the per-worker report).
ALTER TABLE request_events ADD COLUMN target_staff_id bigint REFERENCES staff(id);
CREATE INDEX request_events_action_idx ON request_events (action, created_at);
