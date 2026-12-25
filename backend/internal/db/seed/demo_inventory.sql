-- Demo warehouse (SEED_DEMO=true), loaded once when there are no materials yet.

-- 7 and 8 are the same thing of two makers: separate cards, one group of analogues
INSERT INTO material_groups (id, name_uz, name_ru) VALUES (1, 'Silikon germetik 280 ml', 'Герметик силиконовый 280 мл');
SELECT setval('material_groups_id_seq', 100);

INSERT INTO materials (id, name_uz, name_ru, brand, article, unit, price, cost, min_qty, group_id) VALUES
 (1, 'Rezina prokladka ½″',      'Прокладка резиновая ½″',      '',        '',         'шт',   3000,  2000, 20, NULL),
 (2, 'FUM lenta',                'Лента ФУМ',                   '',        '',         'шт',  10000,  7000,  5, NULL),
 (3, 'Sifon (rakovina uchun)',   'Сифон для раковины',          '',        '',         'шт',  45000, 32000,  3, NULL),
 (4, 'LED lampa E27 10 Vt',      'Лампа LED E27 10 Вт',         '',        '',         'шт',  18000, 12000, 10, NULL),
 (5, 'Avtomat 16 A',             'Автомат 16 А',                'IEK',     'MVA20-1-016-C', 'шт', 60000, 42000, 2, NULL),
 (6, 'Kabel VVG 3×2,5',          'Кабель ВВГ 3×2,5',            '',        '',         'м',   12000,  9000, 50, NULL),
 (7, 'Silikon germetik 280 ml',  'Герметик силиконовый 280 мл', 'Ceresit', 'CS25',     'шт',  48000, 36000,  5, 1),
 (8, 'Silikon germetik 280 ml',  'Герметик силиконовый 280 мл', 'Soudal',  'SIL-U280', 'шт',  42000, 31000,  5, 1);
SELECT setval('materials_id_seq', 100);

INSERT INTO stock (material_id, holder_id, qty) VALUES
 (1, NULL, 100), (2, NULL, 12), (3, NULL, 2), (4, NULL, 40), (5, NULL, 6), (6, NULL, 120), (7, NULL, 10), (8, NULL, 8);
INSERT INTO stock_moves (material_id, kind, qty, price, comment)
SELECT s.material_id, 'receipt', s.qty, m.cost, 'Начальный остаток' FROM stock s JOIN materials m ON m.id = s.material_id ORDER BY 1;
INSERT INTO item_codes (code, code_key, material_id) VALUES ('4015000071925', 'G:04015000071925', 7), ('5411183000018', 'G:05411183000018', 8);

INSERT INTO tools (inv_number, name, brand, serial_number, next_check) VALUES
 ('INV-0001', 'Перфоратор HR2470', 'Makita', '482913K', NULL),
 ('INV-0002', 'Прочистная машина K-45', 'Ridgid', 'K45-7731', NULL),
 ('INV-0003', 'Стремянка 7 ступеней', '', '', NULL),
 ('INV-0004', 'Мультиметр 117', 'Fluke', '39940218', (now() + interval '20 days')::date);
INSERT INTO item_codes (code, code_key, tool_id) SELECT serial_number, 'S:' || replace(serial_number, '-', ''), id FROM tools WHERE serial_number <> '';
