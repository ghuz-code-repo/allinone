-- Warehouse documents (receipt, issue, transfer …), goods of different makers as separate items, codes and serial numbers.

-- "The same" goods of different makers are different items; a group ties the analogues together.
CREATE TABLE material_groups (
    id      bigserial PRIMARY KEY,
    name_uz text NOT NULL,
    name_ru text NOT NULL
);

ALTER TABLE materials
    ADD COLUMN brand    text NOT NULL DEFAULT '',             -- maker: Ceresit, Tytan …
    ADD COLUMN article  text NOT NULL DEFAULT '',             -- the maker's article
    ADD COLUMN cost     bigint CHECK (cost >= 0),             -- purchase price per unit: the last receipt with a price
    ADD COLUMN group_id bigint REFERENCES material_groups(id);
CREATE INDEX materials_group ON materials (group_id) WHERE group_id IS NOT NULL;

ALTER TABLE tools
    ADD COLUMN serial_number text NOT NULL DEFAULT '',
    ADD COLUMN brand         text NOT NULL DEFAULT '';

-- Warehouse documents. The lines are the moves of the journal, so a document never disagrees with the balances.
CREATE TABLE stock_docs (
    id                bigserial PRIMARY KEY,
    kind              text NOT NULL CHECK (kind IN ('receipt','issue','return','transfer','writeoff','adjust','regrade')),
    number            text NOT NULL UNIQUE,
    doc_date          date NOT NULL,
    complex_id        bigint REFERENCES complexes(id),        -- the warehouse (empty: the common one)
    to_complex_id     bigint REFERENCES complexes(id),        -- transfer: where to (empty: the common one)
    holder_id         bigint REFERENCES staff(id),            -- worker for issue / return, or whose hands are counted
    counterparty      text,                                   -- receipt: supplier
    counterparty_stir text,
    basis             text,                                   -- contract, invoice
    comment           text,
    created_by        bigint REFERENCES staff(id),
    created_at        timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX stock_docs_date ON stock_docs (doc_date);

-- numbers run without gaps within a kind and a year
CREATE TABLE doc_counters (
    code text NOT NULL,
    year int NOT NULL,
    last int NOT NULL,
    PRIMARY KEY (code, year)
);

ALTER TABLE stock_moves
    ADD COLUMN doc_id           bigint REFERENCES stock_docs(id),
    ADD COLUMN price            bigint CHECK (price >= 0),    -- per unit at the moment of the operation
    ADD COLUMN pair_material_id bigint REFERENCES materials(id), -- regrade: the other item of the pair
    DROP CONSTRAINT stock_moves_kind_check,
    ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receipt','issue','return','writeoff','adjust','transfer','regrade'));
CREATE INDEX stock_moves_doc ON stock_moves (doc_id) WHERE doc_id IS NOT NULL;
CREATE INDEX stock_moves_created ON stock_moves (created_at);
-- operations recorded before prices were kept: the current price is the best known one
UPDATE stock_moves mv SET price = m.price FROM materials m WHERE m.id = mv.material_id;

-- What every operation did to the balance of each place. Quantities of adjust and regrade are signed in the journal.
CREATE VIEW stock_effects AS
    SELECT id AS move_id, material_id, kind, NULL::bigint AS holder_id, complex_id,
           CASE WHEN kind IN ('receipt','return') THEN qty ELSE -qty END AS delta, price, doc_id, request_id, created_at
    FROM stock_moves WHERE kind IN ('receipt','return','issue','transfer')
    UNION ALL
    SELECT id, material_id, kind, NULL, to_complex_id, qty, price, doc_id, request_id, created_at
    FROM stock_moves WHERE kind = 'transfer'
    UNION ALL
    SELECT id, material_id, kind, holder_id, NULL, CASE kind WHEN 'issue' THEN qty ELSE -qty END, price, doc_id, request_id, created_at
    FROM stock_moves WHERE kind IN ('issue','return')
    UNION ALL
    SELECT id, material_id, kind, holder_id, CASE WHEN holder_id IS NULL THEN complex_id END,
           CASE kind WHEN 'writeoff' THEN -qty ELSE qty END, price, doc_id, request_id, created_at
    FROM stock_moves WHERE kind IN ('writeoff','adjust','regrade');

-- Codes read by a camera or a hand scanner: bar codes and QR codes of goods, serial numbers of tools.
-- An unknown code is remembered without an item and can be bound later.
CREATE TABLE item_codes (
    id          bigserial PRIMARY KEY,
    code        text NOT NULL,
    code_key    text NOT NULL UNIQUE,                         -- see domain.ParseCode
    material_id bigint REFERENCES materials(id) ON DELETE CASCADE,
    tool_id     bigint REFERENCES tools(id) ON DELETE CASCADE,
    note        text,
    scans       int NOT NULL DEFAULT 1,
    first_seen  timestamptz NOT NULL DEFAULT now(),
    last_seen   timestamptz NOT NULL DEFAULT now(),
    seen_by     bigint REFERENCES staff(id),
    CHECK (num_nonnulls(material_id, tool_id) <= 1)
);
CREATE INDEX item_codes_material ON item_codes (material_id) WHERE material_id IS NOT NULL;
