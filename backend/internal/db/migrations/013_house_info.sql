-- "My house": information the management company publishes for residents of a particular house
-- (address and entrances, lifts, security, rubbish, rules, useful phones…). house_id NULL = shown in every house.

CREATE TABLE house_info (
    id         bigserial PRIMARY KEY,
    house_id   bigint REFERENCES houses(id) ON DELETE CASCADE,
    icon       text NOT NULL DEFAULT 'ℹ️',
    title_uz   text NOT NULL,
    title_ru   text NOT NULL,
    body_uz    text NOT NULL DEFAULT '',
    body_ru    text NOT NULL DEFAULT '',
    sort       int NOT NULL DEFAULT 100,
    active     boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by bigint REFERENCES staff(id)
);
CREATE INDEX house_info_house ON house_info (house_id, sort);
