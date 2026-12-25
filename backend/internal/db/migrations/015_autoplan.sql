-- Automatic planning: new requests get a worker and a visit time by themselves; the dispatcher edits the plan.
ALTER TABLE requests
    ADD COLUMN autoplan          boolean NOT NULL DEFAULT true,  -- false: the dispatcher plans this one by hand
    ADD COLUMN visit_auto        boolean NOT NULL DEFAULT false, -- the current visit was placed by the planner
    ADD COLUMN autoplan_tried_at timestamptz,                    -- last attempt that found no free time
    ADD COLUMN autoplan_note     text;                           -- why the planner could not place it

-- requests that existed before stay with the dispatcher: nothing is planned or sent behind their back
UPDATE requests SET autoplan = false;

CREATE INDEX requests_autoplan ON requests (created_at) WHERE autoplan AND status = 'new' AND visit_at IS NULL;
