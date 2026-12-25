-- Inventory: consumables (counted, written off to requests) and tools (single items with an inventory number).

CREATE TABLE materials (
    id        bigserial PRIMARY KEY,
    name_uz   text NOT NULL,
    name_ru   text NOT NULL,
    unit      text NOT NULL DEFAULT 'шт',
    ikpu      text,
    price     bigint CHECK (price >= 0),          -- sale price per unit for paid requests, sum
    min_qty   numeric(12,3) NOT NULL DEFAULT 0,   -- warehouse minimum: below it managers are notified
    active    boolean NOT NULL DEFAULT true
);

-- Balances: holder_id NULL = main warehouse, otherwise the staff member's sub-account ("on hands").
CREATE TABLE stock (
    material_id bigint NOT NULL REFERENCES materials(id),
    holder_id   bigint REFERENCES staff(id),
    qty         numeric(12,3) NOT NULL DEFAULT 0 CHECK (qty >= 0)
);
CREATE UNIQUE INDEX stock_material_holder ON stock (material_id, holder_id) NULLS NOT DISTINCT;

-- Journal of every quantity change.
CREATE TABLE stock_moves (
    id          bigserial PRIMARY KEY,
    material_id bigint NOT NULL REFERENCES materials(id),
    kind        text NOT NULL CHECK (kind IN ('receipt','issue','return','writeoff','adjust')),
    qty         numeric(12,3) NOT NULL,
    holder_id   bigint REFERENCES staff(id),       -- worker for issue / return / writeoff
    request_id  bigint REFERENCES requests(id),    -- writeoff to a request
    actor_id    bigint REFERENCES staff(id),
    comment     text,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stock_moves_request ON stock_moves (request_id) WHERE request_id IS NOT NULL;

CREATE TABLE tools (
    id          bigserial PRIMARY KEY,
    inv_number  text NOT NULL UNIQUE,
    name        text NOT NULL,
    holder_id   bigint REFERENCES staff(id),       -- NULL = in the warehouse
    status      text NOT NULL DEFAULT 'ok' CHECK (status IN ('ok','repair','written_off')),
    next_check  date,                               -- next calibration / maintenance
    comment     text,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tool_moves (
    id         bigserial PRIMARY KEY,
    tool_id    bigint NOT NULL REFERENCES tools(id),
    kind       text NOT NULL CHECK (kind IN ('issue','return','transfer','repair','repaired','writeoff')),
    from_id    bigint REFERENCES staff(id),
    to_id      bigint REFERENCES staff(id),
    actor_id   bigint REFERENCES staff(id),
    comment    text,
    created_at timestamptz NOT NULL DEFAULT now()
);
