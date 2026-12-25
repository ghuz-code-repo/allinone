-- Two acts for every request: the defect act (made with the request) and the act of completed work (made when the work
-- is reported or the request is closed). The number contains the request number, so an act is easy to find.
CREATE TABLE request_acts (
    request_id bigint NOT NULL REFERENCES requests(id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('defect','completion')),
    number     text NOT NULL UNIQUE,
    doc_date   date NOT NULL,
    findings   text,   -- defect act: what was found on site
    cause      text,   -- defect act: the cause
    works      text,   -- defect act: what has to be done; act of completed work: what was done
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz,
    updated_by bigint REFERENCES staff(id),
    PRIMARY KEY (request_id, kind)
);

-- Triggers rather than application code: requests are created and closed in several places
-- (residents, dispatchers, auto-closing, mass incidents), and none of them may miss an act.
CREATE FUNCTION request_act_number(kind text, request_id bigint, day date) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE kind WHEN 'defect' THEN 'ДА-' ELSE 'АВР-' END || extract(year FROM day)::int || '-' || lpad(request_id::text, greatest(6, length(request_id::text)), '0')
$$;

CREATE FUNCTION requests_make_acts() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    day date;
BEGIN
    IF TG_OP = 'INSERT' THEN
        day := (NEW.created_at AT TIME ZONE 'Asia/Tashkent')::date;
        INSERT INTO request_acts (request_id, kind, number, doc_date) VALUES (NEW.id, 'defect', request_act_number('defect', NEW.id, day), day);
    END IF;
    IF NEW.status IN ('resident_review', 'closed') THEN
        day := (COALESCE(NEW.closed_at, NEW.resident_review_at, now()) AT TIME ZONE 'Asia/Tashkent')::date;
        -- the work was returned and done again: the act keeps its number and takes the new date
        INSERT INTO request_acts (request_id, kind, number, doc_date) VALUES (NEW.id, 'completion', request_act_number('completion', NEW.id, day), day)
        ON CONFLICT (request_id, kind) DO UPDATE SET doc_date = EXCLUDED.doc_date;
    END IF;
    RETURN NULL;
END $$;
CREATE TRIGGER requests_make_acts AFTER INSERT OR UPDATE OF status ON requests FOR EACH ROW EXECUTE FUNCTION requests_make_acts();

INSERT INTO request_acts (request_id, kind, number, doc_date)
SELECT id, 'defect', request_act_number('defect', id, (created_at AT TIME ZONE 'Asia/Tashkent')::date), (created_at AT TIME ZONE 'Asia/Tashkent')::date
FROM requests;
INSERT INTO request_acts (request_id, kind, number, doc_date)
SELECT id, 'completion', request_act_number('completion', id, d), d
FROM (SELECT id, (COALESCE(closed_at, resident_review_at, updated_at) AT TIME ZONE 'Asia/Tashkent')::date AS d
      FROM requests WHERE status IN ('resident_review', 'closed')) x;

-- Working time: the plan comes from the schedule, absences and holidays; a mark replaces the plan of one day
-- with what really happened (overtime, a day off worked, an absence without leave).
CREATE TABLE timesheet_marks (
    staff_id   bigint NOT NULL REFERENCES staff(id) ON DELETE CASCADE,
    day        date NOT NULL,
    hours      numeric(4,2) NOT NULL CHECK (hours >= 0 AND hours <= 24),
    comment    text,
    updated_by bigint REFERENCES staff(id),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (staff_id, day)
);

-- Time spent on a request: from arrival or start of work to the next step (pause, report …). A step nobody closed
-- for half a day is a forgotten button, not twelve hours of work, so one stretch is limited to 12 hours.
CREATE VIEW request_work AS
SELECT request_id, actor_id AS staff_id, created_at AS since, LEAST(next_at, created_at + interval '12 hours') AS until
FROM (SELECT request_id, actor_kind, actor_id, action, created_at,
             lead(created_at) OVER (PARTITION BY request_id ORDER BY created_at, id) AS next_at
      FROM request_events
      WHERE action IN ('on_site', 'start_work', 'resume', 'pause', 'report', 'assign', 'decline', 'cancel', 'incident_resolved')) e
WHERE actor_kind = 'staff' AND action IN ('on_site', 'start_work', 'resume') AND next_at IS NOT NULL;
