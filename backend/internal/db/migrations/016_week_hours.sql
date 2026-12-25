-- Working hours per weekday: [Mon … Sun], each ["HH:MM","HH:MM"] or null (day off).
-- shift_start / shift_end / work_days stay filled for compatibility (earliest start, latest end, working days).
ALTER TABLE staff ADD COLUMN week_hours jsonb;
UPDATE staff SET week_hours = (
    SELECT jsonb_agg(CASE WHEN d = ANY(work_days)
                          THEN jsonb_build_array(to_char(shift_start, 'HH24:MI'), to_char(shift_end, 'HH24:MI'))
                          ELSE 'null'::jsonb END ORDER BY d)
    FROM generate_series(1, 7) AS d);
ALTER TABLE staff
    ALTER COLUMN week_hours SET DEFAULT '[["09:00","18:00"],["09:00","18:00"],["09:00","18:00"],["09:00","18:00"],["09:00","18:00"],["09:00","18:00"],null]',
    ALTER COLUMN week_hours SET NOT NULL,
    ADD CONSTRAINT staff_week_hours_7 CHECK (jsonb_typeof(week_hours) = 'array' AND jsonb_array_length(week_hours) = 7);
