-- The worker's report goes straight to the resident for acceptance; the dispatcher steps in only when the resident
-- returns the work. Afterwards the dispatcher reviews every closed request (photos, rating) without holding up the resident.

-- No dispatcher approval step any more: reports still waiting for it go to the resident.
UPDATE requests SET status = 'resident_review', resident_review_at = now(), updated_at = now() WHERE status = 'on_review';

ALTER TABLE requests
    ADD COLUMN checked_at   timestamptz,
    ADD COLUMN checked_by   bigint REFERENCES staff(id),
    ADD COLUMN check_remark text; -- NULL: checked without remarks

-- Requests closed before today count as checked: the control starts with today's closures.
UPDATE requests SET checked_at = closed_at
WHERE status = 'closed' AND closed_at < date_trunc('day', now() AT TIME ZONE 'Asia/Tashkent') AT TIME ZONE 'Asia/Tashkent';

CREATE INDEX requests_unchecked_idx ON requests (closed_at) WHERE status = 'closed' AND checked_at IS NULL;
