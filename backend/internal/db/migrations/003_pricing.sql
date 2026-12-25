-- Price list, paid requests and catalog attributes edited by the admin.

-- Price list of services. Prices in sum (UZS). IKPU (MXIK) code is required on fiscal receipts:
-- take it from tasnif.soliq.uz together with the unit code.
CREATE TABLE services (
    id           bigserial PRIMARY KEY,
    title_uz     text NOT NULL,
    title_ru     text NOT NULL,
    category     text NOT NULL DEFAULT '',
    price_type   text NOT NULL DEFAULT 'fixed' CHECK (price_type IN ('fixed','per_unit','from','free')),
    price        bigint NOT NULL DEFAULT 0 CHECK (price >= 0),
    unit         text NOT NULL DEFAULT 'шт',
    ikpu         text,
    vat_percent  int NOT NULL DEFAULT 0 CHECK (vat_percent IN (0, 12)),
    duration_min int NOT NULL DEFAULT 60 CHECK (duration_min > 0),
    active       boolean NOT NULL DEFAULT true,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Zone of responsibility decides who pays: uk = common property (free for the resident),
-- owner = inside the apartment (paid, by the price list), supplier = gas / power / water company.
ALTER TABLE catalog_nodes
    ADD COLUMN responsibility      text NOT NULL DEFAULT 'uk' CHECK (responsibility IN ('uk','owner','supplier')),
    ADD COLUMN service_id          bigint REFERENCES services(id),
    ADD COLUMN supplier_contact_uz text,
    ADD COLUMN supplier_contact_ru text,
    ADD COLUMN duration_min        int NOT NULL DEFAULT 60 CHECK (duration_min > 0);

ALTER TABLE requests
    -- snapshot of the category: later catalog edits do not change existing requests
    ADD COLUMN category_uz       text,
    ADD COLUMN category_ru       text,
    ADD COLUMN paid              boolean NOT NULL DEFAULT false,
    ADD COLUMN service_id        bigint REFERENCES services(id),
    ADD COLUMN price_type        text,
    ADD COLUMN agreed_price      bigint,          -- price shown to the resident when the offer was accepted
    ADD COLUMN final_price       bigint,          -- amount set by the worker in the report
    ADD COLUMN offer_accepted_at timestamptz,
    ADD COLUMN payment_status    text NOT NULL DEFAULT 'none' CHECK (payment_status IN ('none','pending','paid')),
    ADD COLUMN payment_method    text,
    ADD COLUMN paid_at           timestamptz;

UPDATE requests r SET category_uz = c.title_uz, category_ru = c.title_ru
FROM catalog_nodes c WHERE c.id = r.catalog_node_id;

-- Starter price list: example prices for the admin to replace.
INSERT INTO services (id, title_uz, title_ru, category, price_type, price, unit, duration_min) VALUES
 (1, 'Jo‘mrakni almashtirish',            'Замена смесителя',                'Сантехника',   'fixed', 150000, 'шт', 60),
 (2, 'Rozetka yoki kalitni almashtirish', 'Замена розетки или выключателя',  'Электрика',    'fixed',  60000, 'шт', 30),
 (3, 'Eshik qulfini ta’mirlash',          'Ремонт или замена замка двери',   'Окна и двери', 'from',  100000, 'шт', 60),
 (4, 'Diagnostika',                       'Диагностика (выезд мастера)',     'Общее',        'fixed',  50000, 'выезд', 30);
SELECT setval('services_id_seq', 100);

UPDATE catalog_nodes SET responsibility = 'owner', service_id = 2, duration_min = 30 WHERE id = 111;
UPDATE catalog_nodes SET responsibility = 'owner', service_id = 3 WHERE id = 130;

INSERT INTO catalog_nodes (id, parent_id, title_uz, title_ru, hint_uz, hint_ru, priority, sla_react_min, sla_resolve_min,
                           specialization, requires_photo, sort, responsibility, service_id, duration_min) VALUES
 (104, 10, 'Jo‘mrakni almashtirish kerak', 'Нужно заменить смеситель',
  'Yangi jo‘mrakni o‘zingiz sotib olishingiz yoki ustadan so‘rashingiz mumkin.',
  'Новый смеситель можно купить самому или попросить мастера подобрать.',
  'planned', 1440, 10080, 'plumber', false, 5, 'owner', 1, 60);

INSERT INTO catalog_nodes (id, parent_id, title_uz, title_ru, priority, sort, responsibility,
                           supplier_contact_uz, supplier_contact_ru) VALUES
 (112, 11, 'Butun uyda yoki mahallada svet yo‘q', 'Нет света во всём доме или районе', 'urgent', 0, 'supplier',
  'Bu elektr tarmoqlari kompaniyasining hududi. Kvitansiyadagi elektr ta’minoti call-markaziga qo‘ng‘iroq qiling. Agar faqat sizning xonadoningizda svet bo‘lmasa — «Xonadonda svet yo‘q» bandini tanlang.',
  'Это зона электросетей. Позвоните в call-центр поставщика электроэнергии (номер на квитанции). Если света нет только в вашей квартире — выберите «Нет света в квартире».');
