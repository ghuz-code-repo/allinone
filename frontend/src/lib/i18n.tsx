// Texts for the resident Mini App and the worker app. Uzbek texts need review by a native speaker.
export type Lang = "uz" | "ru";

const dict = {
  loading: { uz: "Yuklanmoqda…", ru: "Загрузка…" },
  error: { uz: "Xatolik", ru: "Ошибка" },
  back: { uz: "Orqaga", ru: "Назад" },
  retry: { uz: "Qayta urinish", ru: "Повторить" },
  openInTelegram: { uz: "Ilovani Telegram bot orqali oching.", ru: "Откройте приложение через Telegram-бота." },
  devLogin: { uz: "Dev-kirish (Telegramsiz)", ru: "Dev-вход (без Telegram)" },
  devId: { uz: "Telegram ID (istalgan raqam)", ru: "Telegram ID (любое число)" },
  name: { uz: "Ism", ru: "Имя" },
  enter: { uz: "Kirish", ru: "Войти" },

  phoneNeeded: {
    uz: "Telefon raqamingizni ulashing — u orqali boshqaruv kompaniyasi reestridan xonadoningizni topamiz.",
    ru: "Поделитесь номером телефона — по нему мы найдём вашу квартиру в реестре управляющей компании.",
  },
  phoneDev: { uz: "Telefon (dev rejim)", ru: "Телефон (dev-режим)" },
  save: { uz: "Saqlash", ru: "Сохранить" },

  privacyTitle: { uz: "Maxfiylik siyosati", ru: "Политика конфиденциальности" },
  privacyIntro: {
    uz: "Davom etishdan oldin shaxsiy ma’lumotlaringiz bilan qanday ishlashimizni o‘qing va qabul qiling.",
    ru: "Прежде чем продолжить, прочитайте, как мы работаем с вашими персональными данными, и примите условия.",
  },
  privacyAccept: { uz: "Qabul qilaman", ru: "Принимаю" },
  privacyUpdated: { uz: "Siyosat yangilangan — qaytadan o‘qing va qabul qiling.", ru: "Политика обновилась — прочитайте и примите её ещё раз." },
  privacyAccepted: { uz: "Siz siyosatni qabul qilgansiz.", ru: "Вы приняли политику." },
  privacyRevoke: { uz: "Rozilikni bekor qilish", ru: "Отозвать согласие" },
  privacyRevokeAsk: {
    uz: "Rozilik bekor qilinsa, ilova orqali ariza yuborib va ularni ko‘rib bo‘lmaydi. Bekor qilinsinmi?",
    ru: "После отзыва согласия вы не сможете подавать и смотреть заявки в приложении. Отозвать?",
  },

  linkTitle: { uz: "Kadastr raqamini kiriting", ru: "Введите кадастровый номер" },
  linkHint: {
    uz: "Raqam kadastr pasportida yoki davlat reyestridan ko‘chirmada yozilgan. Yangi va eski ko‘rinishi ham mos keladi. Raqamni davreestr.uz saytidan aniqlash mumkin.",
    ru: "Номер указан в кадастровом паспорте или выписке из госреестра. Подойдёт и новый, и старый вид. Уточнить номер можно на davreestr.uz.",
  },
  cadastre: { uz: "Xonadonning kadastr raqami", ru: "Кадастровый номер помещения" },
  cadastreDigits: { uz: "raqam kiritildi (18 yoki 21 bo‘lishi kerak)", ru: "цифр введено (должно быть 18 или 21)" },
  cadastreFormat: {
    uz: "Kadastr raqami to‘liq emas: yangi raqamda 18 ta, eskisida 21 ta raqam bo‘ladi. Hujjatdagi raqamni to‘liq kiriting.",
    ru: "Номер неполный: в новом 18 цифр, в старом — 21. Введите номер из документа целиком.",
  },
  cadastreNoFlat: {
    uz: "Bu binoning raqami — xonadon raqami yetishmayapti. Oxirgi uch raqamni ham kiriting.",
    ru: "Это номер дома — не хватает номера квартиры. Введите и последние три цифры.",
  },
  next: { uz: "Davom etish", ru: "Продолжить" },
  linkFailed: {
    uz: "Raqam reyestrda topilmadi yoki telefoningiz mulkdorning reyestrdagi telefoniga mos kelmadi. Raqamni tekshiring yoki dispetcherga yuboring — u hujjatlaringiz bo‘yicha kirishni ochadi. Oila a’zolari va ijarachilar mulkdordan havola so‘rashi mumkin.",
    ru: "Номера нет в реестре или ваш телефон не совпал с телефоном собственника. Проверьте номер или отправьте его диспетчеру — он откроет доступ по документам. Члены семьи и арендаторы могут попросить ссылку у собственника.",
  },
  accountBlocked: {
    uz: "Boshqaruv kompaniyasi ilovaga kirishingizni yopdi. Savollar bo‘lsa, dispetcherga qo‘ng‘iroq qiling.",
    ru: "Управляющая компания закрыла вам доступ к приложению. По вопросам звоните диспетчеру.",
  },
  rateLimited: { uz: "Urinishlar ko‘p. Keyinroq urinib ko‘ring yoki dispetcherga yuboring.", ru: "Слишком много попыток. Попробуйте позже или отправьте диспетчеру." },
  sendToDispatcher: { uz: "Dispetcherga tekshiruvga yuborish", ru: "Отправить диспетчеру на проверку" },
  verificationSent: {
    uz: "So‘rov dispetcherga yuborildi. U ma’lumotlarni tekshirib, siz bilan bog‘lanadi — natija Telegramga keladi.",
    ru: "Запрос отправлен диспетчеру. Он проверит данные и свяжется с вами — результат придёт в Telegram.",
  },
  verificationPending: {
    uz: "So‘rovingiz dispetcher tekshiruvida. Tasdiqlangach, Telegramga xabar keladi. Boshqa raqamni ham kiritishingiz mumkin.",
    ru: "Ваш запрос на проверке у диспетчера. Когда подтвердим — придёт сообщение в Telegram. Можно ввести и другой номер.",
  },
  addPremise: { uz: "Yana bir xonadon qo‘shish", ru: "Добавить помещение" },
  notVerified: { uz: "tasdiqlanmagan", ru: "не подтверждено" },

  newRequest: { uz: "Yangi ariza", ru: "Новая заявка" },
  myRequests: { uz: "Mening arizalarim", ru: "Мои заявки" },
  noRequests: { uz: "Hozircha arizalar yo‘q", ru: "Заявок пока нет" },
  where: { uz: "Muammo qayerda?", ru: "Где проблема?" },
  premise: { uz: "Xonadon", ru: "Помещение" },
  call104: { uz: "📞 104 ga qo‘ng‘iroq", ru: "📞 Позвонить 104" },
  yes: { uz: "Ha", ru: "Да" },
  no: { uz: "Yo‘q", ru: "Нет" },
  description: { uz: "Izoh", ru: "Описание" },
  descriptionPh: { uz: "Qisqacha yozing (ixtiyoriy)", ru: "Коротко опишите (необязательно)" },
  descriptionReq: { uz: "Muammoni yozing", ru: "Опишите проблему" },
  photos: { uz: "Suratlar", ru: "Фото" },
  paidService: { uz: "Pullik xizmat", ru: "Платная услуга" },
  paidHint: { uz: "Bu ish xonadon ichida — xonadon egasi hisobidan.", ru: "Работа внутри квартиры — за счёт собственника." },
  acceptOffer: { uz: "Narx va shartlarga roziman", ru: "Согласен с ценой и условиями" },
  acceptOfferNeeded: { uz: "Narxga rozilikni belgilang", ru: "Отметьте согласие с ценой" },
  supplierZone: { uz: "Bu muammoni UK emas, yetkazib beruvchi hal qiladi", ru: "Эту проблему решает не УК, а поставщик" },
  toPay: { uz: "To‘lov", ru: "К оплате" },
  agreedPrice: { uz: "Kelishilgan narx", ru: "Согласованная цена" },
  paidOk: { uz: "To‘langan", ru: "Оплачено" },
  paymentOffline: { uz: "To‘lov usulini dispetcher aytadi.", ru: "Способ оплаты подскажет диспетчер." },
  payPayme: { uz: "Payme orqali to‘lash", ru: "Оплатить через Payme" },
  payClick: { uz: "Click orqali to‘lash", ru: "Оплатить через Click" },
  finalAmount: { uz: "Yakuniy summa, so‘m", ru: "Итоговая сумма, сум" },
  amountRequired: { uz: "Yakuniy summani kiriting", ru: "Укажите итоговую сумму" },
  visit: { uz: "Tashrif", ru: "Визит" },
  masterComes: { uz: "Usta keladi", ru: "Мастер придёт" },
  chooseTime: { uz: "🕑 Qulay vaqtni tanlash", ru: "🕑 Выбрать удобное время" },
  changeTime: { uz: "🕑 Vaqtni o‘zgartirish", ru: "🕑 Изменить время" },
  preferredTime: { uz: "Siz tanlagan vaqt", ru: "Вы выбрали время" },
  noSlots: { uz: "Yaqin kunlarda bo‘sh vaqt yo‘q — dispetcher siz bilan bog‘lanadi.", ru: "На ближайшие дни свободных окон нет — диспетчер свяжется с вами." },
  slotTaken: { uz: "Bu vaqt band bo‘lib qoldi, boshqasini tanlang.", ru: "Это время уже заняли, выберите другое." },
  slotHint: { uz: "Usta shu oraliqda keladi", ru: "Мастер придёт в этот промежуток" },
  payments: { uz: "To‘lovlarim", ru: "Мои платежи" },
  balanceUnavailable: { uz: "Badallar bo‘yicha ma’lumotlar UK hisob tizimi ulanganidan keyin paydo bo‘ladi.", ru: "Данные о начислениях и задолженности появятся после подключения учётной системы УК." },
  paidServices: { uz: "Pullik xizmatlar", ru: "Платные услуги" },
  noPaid: { uz: "Pullik xizmatlar yo‘q", ru: "Платных услуг пока не было" },
  paymentPending: { uz: "To‘lov kutilmoqda", ru: "Ждёт оплаты" },
  finished: { uz: "Yakunlangan", ru: "Завершённые" },
  noActive: { uz: "Faol arizalar yo‘q", ru: "Активных заявок нет" },
  needLogin: { uz: "Login va parolni kiriting", ru: "Введите логин и пароль" },
  needCadastre: { uz: "Kadastr raqamini kiriting", ru: "Введите кадастровый номер" },

  scan: { uz: "Kodni skanerlash", ru: "Сканировать код" },
  scanGoods: { uz: "Materialni skanerlash", ru: "Сканировать материал" },
  scanHint: { uz: "Shtrix-kod, QR yoki seriya raqamini kameraga tuting.", ru: "Наведите камеру на штрихкод, QR или серийный номер." },
  scanManual: { uz: "Kod yoki artikul (qo‘lda)", ru: "Код или артикул вручную" },
  scanPhoto: { uz: "Suratdan o‘qish", ru: "Прочитать с фото" },
  scanNoCamera: { uz: "Kamera ochilmadi. Kodni suratga oling yoki qo‘lda kiriting.", ru: "Камера недоступна. Сфотографируйте код или введите его вручную." },
  scanNotRead: { uz: "Suratda kod topilmadi — yaqinroqdan, aniq suratga oling.", ru: "Код на фото не найден — снимите ближе и резче." },
  scanUnknown: { uz: "Kod hali tanilmadi, lekin eslab qolindi. Dispetcher uni tovarga biriktiradi.", ru: "Код пока не опознан, но сохранён. Диспетчер привяжет его к товару." },
  scanNotOnHands: { uz: "Bu material sizda ro‘yxatda yo‘q — dispetcherga ayting.", ru: "Этот материал на вас не числится — сообщите диспетчеру." },
  onHands: { uz: "sizda", ru: "на вас" },
  regradeAsk: { uz: "Sizda boshqa firma mahsuloti yozilgan:", ru: "На вас числится другая фирма:" },
  regradeYes: { uz: "O‘rniga ishlatdim", ru: "Использовал вместо неё" },
  insteadOf: { uz: "o‘rniga", ru: "вместо" },
  holder: { uz: "kimda", ru: "у кого" },
  warehouse: { uz: "omborda", ru: "на складе" },
  close: { uz: "Yopish", ru: "Закрыть" },

  acts: { uz: "Dalolatnomalar", ru: "Акты" },
  actDefect: { uz: "Nuqsonlar dalolatnomasi", ru: "Дефектный акт" },
  actCompletion: { uz: "Bajarilgan ishlar dalolatnomasi", ru: "Акт выполненных работ" },
  actOpen: { uz: "Ochish", ru: "Открыть" },
  actEdit: { uz: "To‘ldirish", ru: "Заполнить" },
  actLater: { uz: "Bajarilgan ishlar dalolatnomasi hisobotdan keyin paydo bo‘ladi.", ru: "Акт выполненных работ появится после отчёта мастера." },
  actFindings: { uz: "Aniqlangan nuqsonlar", ru: "Выявленные дефекты" },
  actCause: { uz: "Sababi", ru: "Причина" },
  actTodo: { uz: "Bajarilishi kerak bo‘lgan ishlar", ru: "Необходимые работы" },
  actDone: { uz: "Bajarilgan ishlar", ru: "Выполненные работы" },
  print: { uz: "Chop etish", ru: "Печать" },
  needComment: { uz: "Izoh yozing", ru: "Напишите комментарий" },
  needReason: { uz: "Sababini yozing", ru: "Укажите причину" },
  faq: { uz: "Ko‘p beriladigan savollar", ru: "Частые вопросы" },
  myHouse: { uz: "Uyim haqida", ru: "Мой дом" },
  myHouseEmpty: { uz: "Boshqaruv kompaniyasi hali bu uy haqida ma’lumot qo‘shmagan", ru: "Управляющая компания пока не добавила информацию об этом доме" },
  mediaOpen: { uz: "Ochish", ru: "Открыть" },
  mediaClose: { uz: "Yopish", ru: "Закрыть" },
  myHouseNoVerified: { uz: "Xonadoningiz tasdiqlangandan keyin uy haqidagi ma’lumot ko‘rinadi", ru: "Информация о доме появится после подтверждения вашего помещения" },
  asap: { uz: "Imkon qadar tezroq", ru: "Как можно скорее" },
  asapHint: { uz: "Usta birinchi bo‘sh vaqtda keladi, dispetcher siz bilan kelishadi", ru: "Мастер придёт в первое свободное время, диспетчер согласует с вами" },
  lowRatingAsk: { uz: "Nima yoqmadi? Sababni tanlang — rahbariyatga yetkazamiz", ru: "Что не так? Выберите причину — передадим руководству" },
  lowRatingNeed: { uz: "Sababni tanlang yoki yozing", ru: "Выберите причину или напишите" },
  lowRatingSent: { uz: "Rahmat, rahbariyatga yetkazdik", ru: "Спасибо, передали руководству" },
  lowRatingReopened: { uz: "Ariza qayta ishga qaytarildi. Dispetcher siz bilan bog‘lanadi", ru: "Заявка снова в работе. Диспетчер свяжется с вами" },
  callDispatcher: { uz: "Dispetcherga qo‘ng‘iroq", ru: "Позвонить в диспетчерскую" },
  utilities: { uz: "Kommunal xizmatlar", ru: "Коммунальные услуги" },
  utilitiesHint: { uz: "Resurs ta’minotchilarining saytlari va to‘lov sahifalari", ru: "Сайты поставщиков и страницы оплаты" },
  residents: { uz: "Yashovchilarni qo‘shish", ru: "Добавить жильцов" },
  residentsHint: {
    uz: "Oila a’zolari barcha arizalar va to‘lovlarni ko‘radi. Ijarachi faqat o‘z arizalarini ko‘radi. Havola bir martalik.",
    ru: "Члены семьи видят все заявки и платежи квартиры. Арендатор — только свои заявки. Ссылка одноразовая.",
  },
  inviteFamily: { uz: "Oila a’zosini taklif qilish", ru: "Пригласить члена семьи" },
  inviteTenant: { uz: "Ijarachini taklif qilish", ru: "Пригласить арендатора" },
  inviteReady: { uz: "Havolani yuboring — u bot orqali kiradi", ru: "Отправьте ссылку — человек войдёт через бота" },
  inviteValid: { uz: "Amal qiladi", ru: "Действует до" },
  share: { uz: "Telegramda yuborish", ru: "Отправить в Telegram" },
  copy: { uz: "Nusxa olish", ru: "Скопировать" },
  copied: { uz: "Nusxa olindi", ru: "Скопировано" },
  whoHasAccess: { uz: "Kirish huquqi borlar", ru: "У кого есть доступ" },
  revoke: { uz: "Kirishni olib tashlash", ru: "Закрыть доступ" },
  confirmRevoke: { uz: "Kirishni olib tashlaymizmi?", ru: "Закрыть доступ?" },
  roleOwner: { uz: "egasi", ru: "владелец" },
  roleFamily: { uz: "oila a’zosi", ru: "член семьи" },
  roleTenant: { uz: "ijarachi", ru: "арендатор" },
  you: { uz: "siz", ru: "вы" },
  onlyOwner: { uz: "Faqat xonadon egasi taklif qila oladi", ru: "Приглашать может только владелец" },
  haveInvite: { uz: "Egasidan taklif havolasi bormi? Uni shu yerga qo‘ying", ru: "Есть ссылка-приглашение от владельца? Вставьте её сюда" },
  inviteInvalid: { uz: "Havola eskirgan yoki ishlatilgan — egasidan yangisini so‘rang", ru: "Ссылка устарела или уже использована — попросите у владельца новую" },
  other: { uz: "Boshqa", ru: "Другое" },
  otherTitle: { uz: "Ro‘yxatda yo‘q muammo", ru: "Проблемы нет в списке" },
  otherHint: {
    uz: "Muammoni o‘z so‘zlaringiz bilan yozing: nima bo‘ldi, qayerda, qachondan beri. Dispetcher o‘qib, ustani yuboradi.",
    ru: "Опишите проблему своими словами: что случилось, где именно, с какого времени. Диспетчер прочитает и направит мастера.",
  },
  prices: { uz: "Xizmatlar narxi", ru: "Прайс на услуги" },
  pricesHint: {
    uz: "Xonadon ichidagi ishlar pullik. Umumiy mulk (kirish, lift, tom, quvurlar stoyagi) ta’miri bepul.",
    ru: "Работы внутри квартиры — платные. Ремонт общего имущества (подъезд, лифт, кровля, стояки) — бесплатно.",
  },
  pricesEmpty: { uz: "Narxlar ro‘yxati hali to‘ldirilmagan", ru: "Прайс пока не заполнен" },
  order: { uz: "Buyurtma berish", ru: "Заказать" },
  knownIssue: { uz: "Bu muammo bizga ma’lum", ru: "Об этой проблеме уже известно" },
  until: { uz: "Taxminiy tugash", ru: "Ожидаемое окончание" },
  notifyWhenFixed: { uz: "Bartaraf etilganda xabar bering", ru: "Сообщите, когда устраните" },
  willNotify: { uz: "✓ Bartaraf etilganda xabar beramiz", ru: "✓ Сообщим, когда устраним" },
  similarExists: { uz: "Qo‘shnilaringiz allaqachon ariza qoldirgan", ru: "Соседи уже оставили заявку" },
  joinRequest: { uz: "Qo‘shilish va holatini kuzatish", ru: "Присоединиться и следить за статусом" },
  followingShort: { uz: "✓ Xabar beramiz", ru: "✓ Сообщим" },
  showMoreNotices: { uz: "Yana xabarlar", ru: "Ещё уведомления" },
  showLess: { uz: "Yig‘ish", ru: "Свернуть" },
  otherBelow: {
    uz: "Agar muammongiz boshqacha bo‘lsa — uni quyidan tanlang, ariza alohida ko‘rib chiqiladi.",
    ru: "Если у вас другая проблема — выберите её ниже, заявка будет рассмотрена отдельно.",
  },
  otherProblem: { uz: "Agar muammongiz boshqacha bo‘lsa — quyida ariza qoldiring.", ru: "Если у вас другая проблема — оформите заявку ниже." },
  followingNote: { uz: "Siz qo‘shnining arizasiga qo‘shildingiz: bajarilganda xabar olasiz.", ru: "Вы присоединились к заявке соседа: когда её выполнят, придёт сообщение." },
  partOfIncident: { uz: "Ommaviy nosozlik", ru: "Массовая неисправность" },
  manual: { uz: "Darslik", ru: "Учебник" },
  lesson: { uz: "Dars", ru: "Урок" },
  manualFailed: { uz: "Darslik ochilmadi. Internetni tekshiring va sahifani yangilang.", ru: "Учебник не открылся. Проверьте интернет и обновите страницу." },
  myStock: { uz: "Ombor", ru: "Склад" },
  materials: { uz: "Materiallar", ru: "Материалы" },
  tools: { uz: "Asboblar", ru: "Инструмент" },
  usedMaterials: { uz: "Sarflangan materiallar", ru: "Израсходованы материалы" },
  nothingOnHands: { uz: "Qo‘lingizda hech narsa yo‘q", ru: "На руках ничего нет" },
  materialsHint: { uz: "Ishlatilgan miqdorni kiriting — u sizning hisobingizdan yechiladi", ru: "Укажите, сколько израсходовали — спишется с вашего подотчёта" },
  answerQuestion: { uz: "Yuqoridagi savolga javob bering", ru: "Ответьте на вопрос выше" },
  photoRequired: { uz: "Kamida bitta surat kerak", ru: "Нужно хотя бы одно фото" },
  submit: { uz: "Yuborish", ru: "Отправить" },
  created: { uz: "Ariza yuborildi", ru: "Заявка отправлена" },

  status: { uz: "Holat", ru: "Статус" },
  master: { uz: "Usta", ru: "Мастер" },
  deadline: { uz: "Muddat", ru: "Срок" },
  history: { uz: "Tarix", ru: "История" },
  checkRemark: { uz: "Dispetcher izohi", ru: "Замечание диспетчера" },
  accept: { uz: "Qabul qilaman", ru: "Принять работу" },
  reject: { uz: "Izohim bor", ru: "Есть замечания" },
  rejectPh: { uz: "Nima noto‘g‘ri?", ru: "Что не так?" },
  rate: { uz: "Baho", ru: "Оценка" },
  comment: { uz: "Izoh", ru: "Комментарий" },
  cancelRequest: { uz: "Arizani bekor qilish", ru: "Отменить заявку" },
  confirmCancel: { uz: "Arizani bekor qilasizmi?", ru: "Отменить заявку?" },
  thanks: { uz: "Rahmat!", ru: "Спасибо!" },

  // worker
  login: { uz: "Login", ru: "Логин" },
  password: { uz: "Parol", ru: "Пароль" },
  sessionOver: { uz: "Seans tugadi — qaytadan kiring.", ru: "Сеанс закончился — войдите снова." },
  telegramKnown: { uz: "Siz o‘z Telegramingizdan kiryapsiz: parol yetarli, kod kerak emas.", ru: "Вы входите из своего Telegram: достаточно пароля, код не нужен." },
  codeSent: { uz: "Bot Telegramingizga 6 xonali kod yubordi. U 5 daqiqa amal qiladi.", ru: "Бот отправил вам в Telegram код из 6 цифр. Он действует 5 минут." },
  code: { uz: "Telegramdagi kod", ru: "Код из Telegram" },
  needCode: { uz: "Koddagi 6 ta raqamni kiriting", ru: "Введите 6 цифр кода" },
  codeAgain: { uz: "Yangi kod yuborish", ru: "Отправить новый код" },
  linkStepTitle: { uz: "Telegramni ulang", ru: "Привяжите Telegram" },
  linkStepWhy: { uz: "Kabinetga parol va Telegramdagi kod bilan kiriladi. Telegramingiz hali ulanmagan — bu bir marta qilinadi.", ru: "Вход в кабинет — по паролю и коду из Telegram. Ваш Telegram ещё не привязан, это делается один раз." },
  linkStep1: { uz: "Botni oching va «Start» tugmasini bosing", ru: "Откройте бота и нажмите «Старт»" },
  linkStep1Phone: { uz: "Yoki kodni telefon kamerasi bilan skanerlang", ru: "Или наведите на код камеру телефона" },
  linkStep2: { uz: "Bot yuborgan kodni kiriting", ru: "Введите код, который пришлёт бот" },
  openBot: { uz: "Botni ochish", ru: "Открыть бота" },
  sendToBot: { uz: "Botga ushbu buyruqni yuboring:", ru: "Отправьте боту команду:" },
  errBadCredentials: { uz: "Login yoki parol noto‘g‘ri", ru: "Неверный логин или пароль" },
  errLocked: { uz: "Urinishlar juda ko‘p. Administratordan blokni olib tashlashni so‘rang yoki kuting, daqiqa:", ru: "Слишком много попыток. Попросите администратора снять блокировку или подождите, минут:" },
  errBadCode: { uz: "Kod noto‘g‘ri", ru: "Неверный код" },
  errCodeExpired: { uz: "Kod eskirgan — yangisini so‘rang", ru: "Код устарел — запросите новый" },
  errLinkFirst: { uz: "Avval botni oching va «Start» tugmasini bosing", ru: "Сначала откройте бота и нажмите «Старт»" },
  errCodeNotSent: { uz: "Kod yuborilmadi. Botni oching, «Start» tugmasini bosing va qayta urinib ko‘ring", ru: "Код не отправился. Откройте бота, нажмите «Старт» и попробуйте ещё раз" },
  logout: { uz: "Chiqish", ru: "Выйти" },
  active: { uz: "Faol", ru: "Активные" },
  done: { uz: "Bajarilgan", ru: "Выполненные" },
  call: { uz: "Qo‘ng‘iroq", ru: "Позвонить" },
  floor: { uz: "qavat", ru: "этаж" },
  entrance: { uz: "podyezd", ru: "подъезд" },
  photosBefore: { uz: "Suratlar (oldin)", ru: "Фото до" },
  photosAfter: { uz: "Suratlar (keyin)", ru: "Фото после" },
  upload: { uz: "Yuklash", ru: "Загрузить" },
  reportComment: { uz: "Bajarilgan ish haqida izoh", ru: "Комментарий к выполненной работе" },
  slaStops: { uz: "Bu sabab bilan to‘xtatilganda muddat hisoblanmaydi.", ru: "Пока заявка на паузе по этой причине, срок не идёт." },
  declineReason: { uz: "Rad etish sababi", ru: "Причина отказа" },
  pauseReason: { uz: "To‘xtatish sababi", ru: "Причина паузы" },
  linkTelegram: { uz: "Telegramni ulash", ru: "Привязать Telegram" },
  needAfterPhoto: { uz: "Avval “keyin” suratini yuklang", ru: "Сначала загрузите фото «после»" },
  unverified: { uz: "tasdiqlanmagan yashovchi", ru: "житель не подтверждён" },
  signInTitle: { uz: "Allinone CRM · Kirish", ru: "Allinone CRM · Вход" },
  workerTitle: { uz: "Allinone · Usta", ru: "Allinone · Исполнитель" },
  staffTitle: { uz: "Allinone · Dispetcherlik", ru: "Allinone · Диспетчерская" },
  nothing: { uz: "Hozircha bo‘sh", ru: "Пока пусто" },
  minutes: { uz: "daq", ru: "мин" },
  addPhoto: { uz: "Rasm qo‘shish", ru: "Добавить фото" },
  removePhoto: { uz: "Rasmni olib tashlash", ru: "Убрать фото" },
  uploading: { uz: "Yuklanmoqda…", ru: "Загрузка…" },
  stageAccepted: { uz: "Usta arizani qabul qildi", ru: "Мастер принял заявку" },
  stageEnRoute: { uz: "Usta sizga yo‘lga chiqdi", ru: "Мастер выехал к вам" },
  stageOnSite: { uz: "Usta joyida", ru: "Мастер на месте" },
  stageWorking: { uz: "Ish bajarilmoqda", ru: "Идёт работа" },
  phoneTitle: { uz: "Allinone’ga xush kelibsiz", ru: "Добро пожаловать в Allinone" },
  phoneShare: { uz: "📱 Raqamni ulashish", ru: "📱 Поделиться номером" },
  phoneWaiting: { uz: "Raqam tekshirilmoqda…", ru: "Проверяем номер…" },
  phoneDenied: {
    uz: "Raqamsiz kirib bo‘lmaydi. Uni bot chatida ham yuborishingiz mumkin — «📱 Raqamni yuborish» tugmasi.",
    ru: "Без номера войти нельзя. Его можно отправить и в чате с ботом — кнопка «📱 Отправить номер».",
  },
  openBotChat: { uz: "Bot chatini ochish", ru: "Открыть чат с ботом" },
  toList: { uz: "Ro‘yxatga", ru: "К списку" },
  crashed: { uz: "Sahifada xatolik yuz berdi.", ru: "На странице произошла ошибка." },
  reload: { uz: "Qayta yuklash", ru: "Перезагрузить" },
} satisfies Record<string, Record<Lang, string>>;

export type Key = keyof typeof dict;

// Texts changed by the admin ("Bot settings → Texts"): loaded from /api/texts before the first render.
let overrides: Record<string, Partial<Record<Lang, string>>> = {};
export const setTextOverrides = (o: typeof overrides) => { overrides = o ?? {}; };
export async function loadTextOverrides(timeoutMs = 1500) {
  try {
    const ctl = new AbortController();
    const timer = setTimeout(() => ctl.abort(), timeoutMs);
    const r = await fetch("/api/texts", { signal: ctl.signal });
    clearTimeout(timer);
    if (r.ok) setTextOverrides(await r.json());
  } catch {
    // offline or slow: the built-in texts are fine
  }
}

// appTexts lists the built-in resident app texts for the editor.
export const appTexts = () => Object.entries(dict).map(([key, v]) => ({ key, uz: v.uz, ru: v.ru }));

export const t = (lang: Lang, k: Key) => overrides[k]?.[lang] || dict[k][lang];

// Interface language before login and for screens without a profile. Russian by default.
const LANG_KEY = "allinone_lang";
export const getUiLang = (): Lang => (localStorage.getItem(LANG_KEY) === "uz" ? "uz" : "ru");
export const setUiLang = (l: Lang) => localStorage.setItem(LANG_KEY, l);

export function LangSwitch({ lang, onChange }: { lang: Lang; onChange: (l: Lang) => void }) {
  const next: Lang = lang === "uz" ? "ru" : "uz";
  return (
    <button type="button" className="small secondary" title={next === "ru" ? "Русский" : "O‘zbekcha"}
      onClick={() => { setUiLang(next); onChange(next); }}>
      {next.toUpperCase()}
    </button>
  );
}

export const statusLabel: Record<string, Record<Lang, string>> = {
  new: { uz: "Yangi", ru: "Новая" },
  assigned: { uz: "Usta tayinlandi", ru: "Назначена" },
  in_progress: { uz: "Bajarilmoqda", ru: "В работе" },
  paused: { uz: "To‘xtatilgan", ru: "На паузе" },
  resident_review: { uz: "Tasdiqlashingiz kutilmoqda", ru: "Ждёт вашего подтверждения" },
  returned: { uz: "Qayta ko‘rib chiqilmoqda", ru: "Возвращена" },
  closed: { uz: "Yopilgan", ru: "Закрыта" },
  cancelled: { uz: "Bekor qilingan", ru: "Отменена" },
};

export const actionLabel: Record<string, Record<Lang, string>> = {
  create: { uz: "Ariza yaratildi", ru: "Заявка создана" },
  assign: { uz: "Usta tayinlandi", ru: "Назначен исполнитель" },
  accept: { uz: "Usta qabul qildi", ru: "Мастер принял" },
  decline: { uz: "Usta rad etdi", ru: "Мастер отказался" },
  en_route: { uz: "Usta yo‘lda", ru: "Выехал" },
  on_site: { uz: "Usta joyida", ru: "На месте" },
  start_work: { uz: "Ish boshlandi", ru: "Начал работу" },
  pause: { uz: "To‘xtatildi", ru: "Пауза" },
  resume: { uz: "Davom ettirildi", ru: "Возобновлено" },
  report: { uz: "Hisobot yuborildi", ru: "Отчёт отправлен" },
  rework: { uz: "Qayta ishlashga", ru: "На доработку" },
  approve: { uz: "Dispetcher tasdiqladi", ru: "Принято диспетчером" }, // earlier flow, kept for old history
  check: { uz: "Dispetcher tekshirdi", ru: "Проверено диспетчером" },
  resident_accept: { uz: "Yashovchi qabul qildi", ru: "Принято жителем" },
  resident_reject: { uz: "Yashovchi izoh qoldirdi", ru: "Есть замечания жителя" },
  auto_close: { uz: "Avtomatik yopildi", ru: "Закрыто автоматически" },
  cancel: { uz: "Bekor qilindi", ru: "Отменено" },
  close: { uz: "Dispetcher yopdi", ru: "Закрыто диспетчером" },
  overdue: { uz: "Muddat o‘tdi", ru: "Просрочено" },
  payment: { uz: "To‘lov qabul qilindi", ru: "Оплата получена" },
  schedule: { uz: "Tashrif vaqti belgilandi", ru: "Назначено время визита" },
  resident_slot: { uz: "Yashovchi qulay vaqtni tanladi", ru: "Житель выбрал удобное время" },
  incident: { uz: "Ommaviy nosozlikka biriktirildi", ru: "Привязана к инциденту" },
  incident_detach: { uz: "Nosozlikdan ajratildi", ru: "Отвязана от инцидента" },
  incident_resolved: { uz: "Nosozlik bartaraf etildi", ru: "Инцидент устранён" },
  unschedule: { uz: "Tashrif vaqti bekor qilindi", ru: "Время визита снято" },
  low_rating: { uz: "Past baho sababi", ru: "Низкая оценка: причина" },
  reopen: { uz: "Yashovchi qayta ishga qaytardi", ru: "Житель вернул в работу" },
  resident_asap: { uz: "Yashovchi imkon qadar tezroq kelishni so‘radi", ru: "Житель просит как можно скорее" },
};

export const pauseReasons: Record<string, Record<Lang, string>> = {
  no_access: { uz: "Xonadonga kirish imkoni yo‘q", ru: "Нет доступа в помещение" },
  need_material: { uz: "Material kerak", ru: "Нужен материал" },
  need_specialist: { uz: "Boshqa mutaxassis kerak", ru: "Нужен другой специалист" },
  need_contractor: { uz: "Pudratchi kerak", ru: "Нужен подрядчик" },
  other: { uz: "Boshqa sabab", ru: "Другая причина" },
};

export const workerActionLabel: Record<string, Record<Lang, string>> = {
  accept: { uz: "Qabul qilish", ru: "Принять" },
  decline: { uz: "Rad etish", ru: "Отказаться" },
  en_route: { uz: "Yo‘lga chiqdim", ru: "Выехал" },
  on_site: { uz: "Joyidaman", ru: "На месте" },
  start_work: { uz: "Ishni boshladim", ru: "Начал работу" },
  pause: { uz: "To‘xtatish", ru: "Пауза" },
  resume: { uz: "Davom ettirish", ru: "Возобновить" },
  report: { uz: "Hisobot yuborish", ru: "Отправить отчёт" },
};

export const priorityLabel: Record<string, Record<Lang, string>> = {
  emergency: { uz: "Avariya", ru: "Аварийная" },
  urgent: { uz: "Shoshilinch", ru: "Срочная" },
  normal: { uz: "Oddiy", ru: "Обычная" },
  planned: { uz: "Rejali", ru: "Плановая" },
};

export const nodeTitle = (n: { titleUz: string; titleRu: string }, lang: Lang) => (lang === "uz" ? n.titleUz : n.titleRu);

export const pick = (lang: Lang, uz: string | null, ru: string | null) => (lang === "uz" ? uz ?? ru : ru ?? uz);

