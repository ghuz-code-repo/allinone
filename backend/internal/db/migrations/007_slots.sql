-- The resident's preferred visit window (chosen from free slots in the Mini App).
ALTER TABLE requests
    ADD COLUMN preferred_from timestamptz,
    ADD COLUMN preferred_to   timestamptz,
    ADD CHECK (preferred_to IS NULL OR preferred_to > preferred_from);
