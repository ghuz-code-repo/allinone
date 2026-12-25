-- Billing adapter stub: outgoing operations are journaled and exported as CSV for the accounting system (e.g. 1C).

CREATE TABLE billing_journal (
    id          bigserial PRIMARY KEY,
    kind        text NOT NULL CHECK (kind IN ('charge','payment')),
    premise_id  bigint NOT NULL REFERENCES premises(id),
    request_id  bigint REFERENCES requests(id),
    amount      bigint NOT NULL CHECK (amount > 0),   -- sum
    ikpu        text,
    method      text,                                 -- for payments
    created_at  timestamptz NOT NULL DEFAULT now(),
    exported_at timestamptz
);
CREATE UNIQUE INDEX billing_journal_once ON billing_journal (kind, request_id) WHERE request_id IS NOT NULL;

CREATE TABLE meter_readings (
    id          bigserial PRIMARY KEY,
    premise_id  bigint NOT NULL REFERENCES premises(id),
    tg_user_id  bigint NOT NULL REFERENCES tg_users(id),
    meter       text NOT NULL CHECK (meter IN ('cold','hot','gas','power')),
    value       numeric(12,3) NOT NULL CHECK (value >= 0),
    created_at  timestamptz NOT NULL DEFAULT now(),
    exported_at timestamptz
);
CREATE INDEX meter_readings_premise ON meter_readings (premise_id, meter, created_at DESC);
