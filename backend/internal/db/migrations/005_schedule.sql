-- Workload calendar: visit times, shifts, absences and public holidays of Uzbekistan.

ALTER TABLE requests
    ADD COLUMN visit_at           timestamptz,
    ADD COLUMN visit_duration_min int NOT NULL DEFAULT 60 CHECK (visit_duration_min > 0);
CREATE INDEX requests_visit ON requests (visit_at) WHERE visit_at IS NOT NULL;

ALTER TABLE staff
    ADD COLUMN shift_start time NOT NULL DEFAULT '09:00',
    ADD COLUMN shift_end   time NOT NULL DEFAULT '18:00',
    ADD COLUMN work_days   int[] NOT NULL DEFAULT '{1,2,3,4,5,6}'; -- ISO weekdays: 1 = Monday ... 7 = Sunday

CREATE TABLE staff_absences (
    id        bigserial PRIMARY KEY,
    staff_id  bigint NOT NULL REFERENCES staff(id),
    date_from date NOT NULL,
    date_to   date NOT NULL CHECK (date_to >= date_from),
    kind      text NOT NULL CHECK (kind IN ('vacation','sick','training','other')),
    comment   text
);

-- Non-working public holidays (Labour Code of the Republic of Uzbekistan). Ramazan hayit and Qurbon hayit
-- move every year: the admin adds them after the official announcement.
CREATE TABLE holidays (
    day   date PRIMARY KEY,
    title text NOT NULL
);

INSERT INTO holidays (day, title)
SELECT make_date(y, m, d), t
FROM generate_series(2026, 2027) AS y,
     (VALUES (1, 1, 'Yangi yil / Новый год'),
             (3, 8, 'Xotin-qizlar kuni / Женский день'),
             (3, 21, 'Navro‘z'),
             (5, 9, 'Xotira va qadrlash kuni / День памяти и почестей'),
             (9, 1, 'Mustaqillik kuni / День независимости'),
             (10, 1, 'O‘qituvchi va murabbiylar kuni / День учителя'),
             (12, 8, 'Konstitutsiya kuni / День Конституции')) AS h(m, d, t);

-- visit duration defaults to the catalog standard
UPDATE requests r SET visit_duration_min = c.duration_min FROM catalog_nodes c WHERE c.id = r.catalog_node_id;
