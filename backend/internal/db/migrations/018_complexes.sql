-- Residential complexes (ЖК): a complex groups houses. Dispatchers and workers serve a list of complexes:
-- a dispatcher sees and manages only the requests of those complexes, a worker is assigned only there.
-- Administrators see everything.

CREATE TABLE complexes (
    id         bigserial PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- The complex a house belongs to by default: its name without the building number
-- ("Allinone Residence, 1-uy" -> "Allinone Residence", "Chilonzor 9-kvartal, 3-uy" -> "Chilonzor 9-kvartal").
CREATE FUNCTION house_complex_name(house text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
    SELECT COALESCE(NULLIF(btrim(regexp_replace(house, ',?\s*(\d+[a-zа-я]?\s*-?\s*uy|(дом|д\.)\s*\d+\S*)\s*$', '', 'i'), ' ,'), ''), house)
$$;

ALTER TABLE houses ADD COLUMN complex_id bigint REFERENCES complexes(id);
INSERT INTO complexes (name) SELECT DISTINCT house_complex_name(name) FROM houses ON CONFLICT DO NOTHING;
UPDATE houses h SET complex_id = c.id FROM complexes c WHERE c.name = house_complex_name(h.name);

-- A house added without a complex (registry import, seed) joins the complex named after it, created if needed.
CREATE FUNCTION houses_default_complex() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.complex_id IS NULL THEN
        INSERT INTO complexes (name) VALUES (house_complex_name(NEW.name)) ON CONFLICT (name) DO NOTHING;
        SELECT id INTO NEW.complex_id FROM complexes WHERE name = house_complex_name(NEW.name);
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER houses_default_complex BEFORE INSERT ON houses FOR EACH ROW EXECUTE FUNCTION houses_default_complex();
ALTER TABLE houses ALTER COLUMN complex_id SET NOT NULL;
CREATE INDEX houses_complex_idx ON houses (complex_id);

CREATE TABLE staff_complexes (
    staff_id   bigint NOT NULL REFERENCES staff(id) ON DELETE CASCADE,
    complex_id bigint NOT NULL REFERENCES complexes(id) ON DELETE CASCADE,
    PRIMARY KEY (staff_id, complex_id)
);
CREATE INDEX staff_complexes_complex_idx ON staff_complexes (complex_id);
-- Until the administrator splits them, current dispatchers and workers keep serving every complex.
INSERT INTO staff_complexes (staff_id, complex_id)
SELECT s.id, c.id FROM staff s CROSS JOIN complexes c WHERE s.role IN ('dispatcher', 'worker');

-- An incident or announcement may cover a whole complex: complex_id set, house_id empty.
-- Both empty: every house of the management company (administrators only).
ALTER TABLE incidents ADD COLUMN complex_id bigint REFERENCES complexes(id);
UPDATE incidents i SET complex_id = h.complex_id FROM houses h WHERE h.id = i.house_id;
