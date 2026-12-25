-- Privacy policy and the residents' consent (law of the Republic of Uzbekistan "On personal data", ZRU-547, art. 21:
-- the operator must be able to prove that the consent was given).
-- A published version is never edited: a new text is a new version, and residents accept it again.
CREATE TABLE privacy_policies (
    version      int PRIMARY KEY,
    body_uz      text NOT NULL,
    body_ru      text NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now(),
    published_by bigint REFERENCES staff(id)
);

CREATE TABLE privacy_consents (
    id          bigserial PRIMARY KEY,
    tg_user_id  bigint NOT NULL REFERENCES tg_users(id) ON DELETE CASCADE,
    version     int NOT NULL REFERENCES privacy_policies(version),
    source      text NOT NULL CHECK (source IN ('bot','app')),
    language    text NOT NULL,                       -- in which language the text was shown
    accepted_at timestamptz NOT NULL DEFAULT now(),
    revoked_at  timestamptz                          -- withdrawn by the resident
);
CREATE UNIQUE INDEX privacy_consents_active ON privacy_consents (tg_user_id, version) WHERE revoked_at IS NULL;

-- Starter text. {company}, {address}, {stir}, {phone} are filled from the settings.
-- It must be checked by a lawyer in Uzbekistan, the Uzbek text also by a native speaker.
INSERT INTO privacy_policies (version, body_uz, body_ru) VALUES (1,
$uz$**Shaxsiy ma’lumotlarni qayta ishlash siyosati**

**1. Operator.** {company} (keyingi o‘rinlarda — boshqaruv kompaniyasi). STIR: {stir}. Manzil: {address}. Telefon: {phone}.

**2. Qanday ma’lumotlarni qayta ishlaymiz**
- Telegram’dagi ism, foydalanuvchi nomi va identifikator;
- siz yuborgan telefon raqami;
- xonadonning kadastr raqami, manzili, maydoni; mulkdorning ismi — boshqaruv kompaniyasi reyestridan;
- arizalar, ularning tavsifi, suratlar, usta tashrifi vaqti, baho va izohlar;
- pullik xizmatlar summasi va to‘lov holati. Bank karta ma’lumotlarini olmaymiz va saqlamaymiz.

**3. Maqsadlar**
- xonadonga bo‘lgan huquqingizni tekshirish va ilovaga kirishni ochish;
- arizalarni qabul qilish, bajarish va nazorat qilish, usta bilan bog‘lash;
- dalolatnoma, hisobot va to‘lovlarni rasmiylashtirish;
- avariya va rejali ishlar haqida xabar berish.

**4. Asos.** Sizning roziligingiz (O‘zbekiston Respublikasining 2019-yil 2-iyuldagi O‘RQ-547-son «Shaxsga doir ma’lumotlar to‘g‘risida»gi Qonuni), shuningdek uyni boshqarish shartnomasi va qonunchilikdagi majburiyatlar.

**5. Kimga beramiz.** Arizani bajaruvchi ustaga — manzil, muammo tavsifi va aloqa uchun telefon. To‘lov tizimlariga — ariza raqami va summa, agar siz ular orqali to‘lasangiz. Davlat organlariga — faqat qonunda belgilangan hollarda. Xabarlar Telegram orqali yetkaziladi: ularni Telegram o‘z qoidalariga muvofiq qayta ishlaydi. Ma’lumotlarni sotmaymiz va reklama uchun bermaymiz.

**6. Saqlash muddati.** Maqsadlarga erishilgunga qadar: siz ilovadan foydalanayotganingizda va qonunchilikda hujjatlarni saqlash uchun belgilangan muddat davomida. Shundan keyin ma’lumotlar yo‘q qilinadi yoki shaxssizlantiriladi.

**7. Sizning huquqlaringiz.** Siz o‘z ma’lumotlaringiz haqida ma’lumot olishingiz, ularni tuzatishni, qayta ishlashni vaqtincha to‘xtatishni yoki yo‘q qilishni talab qilishingiz, rozilikni qaytarib olishingiz, vakolatli organga yoki sudga murojaat qilishingiz mumkin. Murojaat uchun: {phone}, {address}.

**8. Rozilikni qaytarib olish.** Botda /privacy buyrug‘ini yuboring va «Rozilikni qaytarib olish» tugmasini bosing. Shundan keyin ilova orqali xizmat ko‘rsatish to‘xtatiladi; arizalarni telefon orqali berish mumkin.

**9. Voyaga yetmaganlar.** Ilovadan voyaga yetmaganlar ota-onasi yoki vasiysi roziligi bilan foydalanadi.

**10. O‘zgarishlar.** Yangi tahrir ilovada chiqadi va siz undan foydalanishdan oldin uni qayta qabul qilasiz.$uz$,
$ru$**Политика обработки персональных данных**

**1. Оператор.** {company} (далее — управляющая компания). СТИР (ИНН): {stir}. Адрес: {address}. Телефон: {phone}.

**2. Какие данные обрабатываем**
- имя, имя пользователя и идентификатор в Telegram;
- номер телефона, который вы отправили;
- кадастровый номер, адрес и площадь помещения, имя собственника — из реестра управляющей компании;
- заявки, их описания, фотографии, время визита мастера, оценки и комментарии;
- суммы платных услуг и состояние оплаты. Данные банковских карт не получаем и не храним.

**3. Для чего**
- проверить ваше право на помещение и открыть доступ к приложению;
- принять, выполнить и проконтролировать заявку, связать вас с мастером;
- оформить акты, отчёты и оплату;
- сообщать об авариях и плановых работах.

**4. Основание.** Ваше согласие (Закон Республики Узбекистан «О персональных данных» от 02.07.2019 № ЗРУ-547), а также договор управления домом и обязанности по законодательству.

**5. Кому передаём.** Мастеру, который выполняет заявку, — адрес, описание проблемы и телефон для связи. Платёжным системам — номер заявки и сумму, если вы платите через них. Государственным органам — только в случаях, установленных законом. Сообщения доставляет Telegram и обрабатывает их по своим правилам. Данные не продаём и не передаём для рекламы.

**6. Срок хранения.** До достижения целей: пока вы пользуетесь приложением и в течение сроков, которые законодательство устанавливает для хранения документов. После этого данные уничтожаются или обезличиваются.

**7. Ваши права.** Вы можете узнать, какие ваши данные обрабатываются, потребовать исправить их, приостановить обработку или уничтожить, отозвать согласие, обратиться в уполномоченный орган или суд. Обращения: {phone}, {address}.

**8. Отзыв согласия.** Отправьте боту команду /privacy и нажмите «Отозвать согласие». После этого обслуживание через приложение прекращается; заявки можно подать по телефону.

**9. Несовершеннолетние.** Несовершеннолетние пользуются приложением с согласия родителей или опекунов.

**10. Изменения.** Новая редакция появится в приложении, и перед продолжением работы вы примете её заново.$ru$);
