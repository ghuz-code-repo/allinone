-- Mass incidents, announcements, following instead of duplicates, FAQ.

-- Incident (outage, accident: "No water in entrance 3 until 18:00") or announcement (meeting, planned works).
-- Scope: all houses (house_id NULL), a house, or one entrance of a house.
CREATE TABLE incidents (
    id              bigserial PRIMARY KEY,
    kind            text NOT NULL CHECK (kind IN ('incident','announcement')),
    house_id        bigint REFERENCES houses(id),
    entrance        text,
    catalog_node_id bigint REFERENCES catalog_nodes(id), -- residents choosing this problem (or a sub-problem) see the incident
    title_uz        text NOT NULL,
    title_ru        text NOT NULL,
    body_uz         text,
    body_ru         text,
    ends_at         timestamptz,                          -- expected end
    status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active','resolved')),
    notified        boolean NOT NULL DEFAULT false,        -- broadcast sent to residents of the scope
    resolution_uz   text,
    resolution_ru   text,
    created_by      bigint REFERENCES staff(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    resolved_at     timestamptz,
    CHECK (entrance IS NULL OR house_id IS NOT NULL)
);

ALTER TABLE requests ADD COLUMN incident_id bigint REFERENCES incidents(id);
CREATE INDEX requests_incident ON requests (incident_id) WHERE incident_id IS NOT NULL;

-- Residents who joined an existing request or incident instead of creating a duplicate.
CREATE TABLE followers (
    id          bigserial PRIMARY KEY,
    tg_user_id  bigint NOT NULL REFERENCES tg_users(id),
    request_id  bigint REFERENCES requests(id),
    incident_id bigint REFERENCES incidents(id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(request_id, incident_id) = 1)
);
CREATE UNIQUE INDEX followers_request ON followers (tg_user_id, request_id) WHERE request_id IS NOT NULL;
CREATE UNIQUE INDEX followers_incident ON followers (tg_user_id, incident_id) WHERE incident_id IS NOT NULL;

-- Which open requests of neighbours are shown to a resident choosing the same problem:
-- none (problems inside an apartment), entrance (lift, stairwell), house (yard, barrier).
ALTER TABLE catalog_nodes ADD COLUMN dedupe_scope text NOT NULL DEFAULT 'none' CHECK (dedupe_scope IN ('none','entrance','house'));
UPDATE catalog_nodes SET dedupe_scope = 'entrance' WHERE id IN (200, 201, 202, 300, 301);
UPDATE catalog_nodes SET dedupe_scope = 'house' WHERE id IN (400, 401, 112);

CREATE TABLE faq (
    id          bigserial PRIMARY KEY,
    question_uz text NOT NULL,
    question_ru text NOT NULL,
    answer_uz   text NOT NULL,
    answer_ru   text NOT NULL,
    sort        int NOT NULL DEFAULT 0,
    active      boolean NOT NULL DEFAULT true
);

-- Starter FAQ. Uzbek texts must be reviewed by a native speaker.
INSERT INTO faq (question_uz, question_ru, answer_uz, answer_ru, sort) VALUES
 ('Shaxsiy hisob raqamini qayerdan topaman?', 'Где найти номер лицевого счёта?',
  'Kvitansiyaning yuqori qismida — «Shaxsiy hisob» qatorida. UK, gaz yoki elektr kvitansiyasidagi istalgan raqam mos keladi.',
  'В верхней части квитанции, строка «Лицевой счёт». Подойдёт номер с любой квитанции: УК, газа или электроэнергии.', 1),
 ('Xonadon ichidagi ta’mir uchun kim javob beradi?', 'Кто отвечает за ремонт внутри квартиры?',
  'Umumiy mulk (stoyaklar birinchi yopish kraniga qadar, podyezd, lift, hovli) — UK hisobidan. Xonadon ichidagi jihozlar (jo‘mrak, rozetka, eshik qulfi) — egasi hisobidan, pullik xizmat sifatida bajariladi.',
  'Общее имущество (стояки до первого отключающего крана, подъезд, лифт, двор) — за счёт УК. Оборудование внутри квартиры (смеситель, розетки, замок двери) — за счёт собственника, работа выполняется как платная услуга.', 2),
 ('Xonadonda suvni qanday yopaman?', 'Как перекрыть воду в квартире?',
  'Kirish kranlari odatda hojatxonada yoki oshxonada, hisoblagichlar yonida joylashgan. Dastakni quvurga ko‘ndalang buring. Agar suv yuqoridan oqayotgan bo‘lsa — darhol ariza qoldiring.',
  'Вводные краны обычно в санузле или на кухне, рядом со счётчиками. Поверните рычаг поперёк трубы. Если вода течёт сверху — сразу оставьте заявку.', 3),
 ('Gaz hidi kelsa nima qilish kerak?', 'Что делать, если пахнет газом?',
  'Chiroqni yoqmang va o‘chirmang, olov yoqmang. Derazalarni oching, xonadondan chiqing va 104 ga qo‘ng‘iroq qiling. Keyin ilovada ariza qoldiring.',
  'Не включайте и не выключайте свет, не зажигайте огонь. Откройте окна, выйдите из квартиры и позвоните 104. Затем оставьте заявку в приложении.', 4),
 ('Usta qancha vaqtda keladi?', 'Как быстро придёт мастер?',
  'Avariya — 30 daqiqa ichida javob, shoshilinch — 2 soat, oddiy — 1 ish kuni. Tashrif vaqti belgilanganda xabar olasiz.',
  'Аварийная заявка — реакция до 30 минут, срочная — до 2 часов, обычная — в течение рабочего дня. Когда назначат время визита, придёт сообщение.', 5);
