-- Warehouses: the common warehouse of the management company and one warehouse per residential complex (ЖК).
-- A balance lives in one place: the common warehouse (holder and complex empty), a complex warehouse (complex set)
-- or a worker's hands (holder set). Stock moves between the warehouses; any dispatcher works with the common
-- warehouse, a complex warehouse — only its dispatchers.

ALTER TABLE stock
    ADD COLUMN complex_id bigint REFERENCES complexes(id),
    ADD COLUMN min_qty    numeric(12,3) NOT NULL DEFAULT 0 CHECK (min_qty >= 0), -- minimum of a complex warehouse
    ADD CONSTRAINT stock_location CHECK (holder_id IS NULL OR complex_id IS NULL);
DROP INDEX stock_material_holder;
CREATE UNIQUE INDEX stock_material_location ON stock (material_id, holder_id, complex_id) NULLS NOT DISTINCT;

-- complex_id: the warehouse of the operation (empty: the common one); to_complex_id: where a transfer goes
ALTER TABLE stock_moves
    ADD COLUMN complex_id    bigint REFERENCES complexes(id),
    ADD COLUMN to_complex_id bigint REFERENCES complexes(id),
    DROP CONSTRAINT stock_moves_kind_check,
    ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receipt','issue','return','writeoff','adjust','transfer'));

-- a tool in a warehouse (no holder) lies in the common one or in a complex warehouse
ALTER TABLE tools
    ADD COLUMN complex_id bigint REFERENCES complexes(id),
    ADD CONSTRAINT tools_location CHECK (holder_id IS NULL OR complex_id IS NULL);

ALTER TABLE tool_moves
    ADD COLUMN complex_id    bigint REFERENCES complexes(id),
    ADD COLUMN to_complex_id bigint REFERENCES complexes(id),
    DROP CONSTRAINT tool_moves_kind_check,
    ADD CONSTRAINT tool_moves_kind_check CHECK (kind IN ('issue','return','transfer','repair','repaired','writeoff','relocate'));
