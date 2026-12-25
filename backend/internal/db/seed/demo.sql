-- Demo data for local development (SEED_DEMO=true). Not for production.
-- Demo staff accounts are created in Go (service.SeedDemoStaff) so passwords are hashed at runtime.

INSERT INTO houses (id, name, region, city, mahalla, street, building) VALUES
 (1, 'Allinone Residence, 1-uy', 'Toshkent shahri', 'Yunusobod tumani', 'Bog‘ishamol', 'Amir Temur shoh ko‘chasi', '1');

INSERT INTO premises (id, house_id, kind, entrance, floor, number, area) VALUES
 (1, 1, 'apartment', '1', 1, '1', 54.20),
 (2, 1, 'apartment', '1', 1, '2', 72.50),
 (3, 1, 'apartment', '1', 2, '3', 54.20),
 (4, 1, 'apartment', '1', 2, '4', 72.50),
 (5, 1, 'apartment', '2', 1, '5', 88.00),
 (6, 1, 'apartment', '2', 1, '6', 61.30),
 (7, 1, 'parking',   NULL, -1, 'P-12', 13.25);

INSERT INTO owners (id, full_name, phone, language) VALUES
 (1, 'Karimov Aziz',      '998901112233', 'uz'),
 (2, 'Петрова Анна',      '998935556677', 'ru'),
 (3, 'Yusupova Dilnoza',  NULL,           'uz'),
 (4, 'Ахмедов Рустам',    '998977778899', 'ru');

INSERT INTO premise_owners (premise_id, owner_id) VALUES
 (1, 1), (7, 1), (2, 2), (3, 3), (4, 4), (5, 4);

INSERT INTO account_ids (premise_id, kind, value, value_norm) VALUES
 (1, 'uk', '100001', '100001'), (1, 'supplier', 'GAZ-500001', 'GAZ500001'),
 (2, 'uk', '100002', '100002'), (2, 'contract', 'D-2024/17', 'D202417'),
 (3, 'uk', '100003', '100003'),
 (4, 'uk', '100004', '100004'),
 (5, 'uk', '100005', '100005'),
 (6, 'uk', '100006', '100006'),
 (7, 'uk', '100107', '100107');

-- cadastral numbers are what residents sign in with: new form for all, the old one is still in the papers of flats 1 and 3
INSERT INTO account_ids (premise_id, kind, value, value_norm) VALUES
 (1, 'cadastre', '10:08:01:01:01:00001:001', '100801010100001001'),
 (1, 'cadastre', '10:08:01:01:01:5001:0001:001', '100801010150010001001'),
 (2, 'cadastre', '10:08:01:01:01:00001:002', '100801010100001002'),
 (3, 'cadastre', '10:08:01:01:01:00001:003', '100801010100001003'),
 (3, 'cadastre', '10:08:01:01:01:5001:0001:003', '100801010150010001003'),
 (4, 'cadastre', '10:08:01:01:01:00001:004', '100801010100001004'),
 (5, 'cadastre', '10:08:01:01:01:00001:005', '100801010100001005'),
 (6, 'cadastre', '10:08:01:01:01:00001:006', '100801010100001006'),
 (7, 'cadastre', '10:08:01:01:01:00001/007', '100801010100001007');

SELECT setval('houses_id_seq', 100);
SELECT setval('premises_id_seq', 1000);
SELECT setval('owners_id_seq', 1000);
