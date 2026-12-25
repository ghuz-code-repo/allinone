-- The price list is shown to residents: the category needs an Uzbek title too.
ALTER TABLE services ADD COLUMN category_uz text NOT NULL DEFAULT '';

UPDATE services SET category_uz = CASE category
    WHEN 'Сантехника'   THEN 'Santexnika'
    WHEN 'Электрика'    THEN 'Elektr'
    WHEN 'Окна и двери' THEN 'Deraza va eshiklar'
    WHEN 'Общее'        THEN 'Umumiy'
    ELSE '' END;
