-- Residents sign in with the cadastral number of their premise instead of a personal account.
-- A premise may have two numbers: the new form (resolution No. 555 of 09.09.2024, 18 digits) and the old one (21 digits)
-- printed in earlier documents. Personal accounts stay in the registry for the accounting system only.
ALTER TABLE account_ids
    DROP CONSTRAINT account_ids_kind_check,
    ADD CONSTRAINT account_ids_kind_check CHECK (kind IN ('cadastre','uk','supplier','contract'));
CREATE INDEX account_ids_premise ON account_ids (premise_id, kind);

UPDATE faq SET
    question_uz = 'Kadastr raqamini qayerdan topaman?',
    question_ru = 'Где найти кадастровый номер квартиры?',
    answer_uz = 'Uy-joyga egalik huquqi to‘g‘risidagi hujjatda (kadastr pasporti yoki davlat reyestridan ko‘chirma). Yangi ko‘rinishi: 10:01:01:01:01:00012:045, eskisi: 10:01:01:01:01:0001:0001:045 — ikkalasi ham mos keladi. Hujjat qo‘lingizda bo‘lmasa, raqamni davreestr.uz saytidan aniqlash mumkin.',
    answer_ru = 'В документе о праве на жильё (кадастровый паспорт или выписка из государственного реестра). Новый вид: 10:01:01:01:01:00012:045, старый: 10:01:01:01:01:0001:0001:045 — подойдёт любой. Если документа под рукой нет, номер можно уточнить на сайте davreestr.uz.'
WHERE question_ru = 'Где найти номер лицевого счёта?';

-- the admin's own wording of these messages that still tells people to enter a personal account: back to the built-in texts
DELETE FROM text_overrides WHERE key IN ('bot:registered', 'bot:verify_approved', 'bot:verify_rejected', 'bot:staff_verification',
        'app:linkTitle', 'app:linkHint', 'app:account', 'app:needAccount', 'app:questionArea', 'app:linkFailed')
    AND (ru ILIKE '%лицев%' OR ru LIKE '%ЛС%' OR uz ILIKE '%hisob%' OR uz LIKE '%ShH%');
