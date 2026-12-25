# Allinone CRM: ustalar uchun darslik

Bu darslik ustaga tizimda har kuni qanday ishlashni tushuntiradi. Texnik bilim talab qilinmaydi. Dispetcher va administrator uchun to‘liq darslik rus tilida: [STAFF_MANUAL.md](STAFF_MANUAL.md).

Ekran suratlari o‘quv ma’lumotlari bilan olingan: ismlar, telefonlar va manzillar o‘ylab topilgan.

# Darslar

## 1. Tizim qanday ishlaydi

Yashovchi arizani Telegram orqali yuboradi yoki dispetcherga qo‘ng‘iroq qiladi. Tizim ustani va tashrif vaqtini o‘zi tanlaydi. Usta ishni bajaradi va suratli hisobot yuboradi, yashovchi natijani qabul qiladi.

![Arizaning yo‘li](manual/img/flow-status-uz.svg)

| Holat | Nima bo‘lyapti | Siz nima qilasiz |
| --- | --- | --- |
| **Usta tayinlandi** | Ariza sizga berildi | «Qabul qilish», keyin «Yo‘lga chiqdim» |
| **Bajarilmoqda** | Yo‘ldasiz, joyidasiz yoki ishlayapsiz | Ishni tugating, hisobot yuboring |
| **To‘xtatilgan** | Ish to‘xtagan, sababi ko‘rsatilgan | Sabab hal bo‘lgach, «Davom ettirish» |
| **Yashovchi qabulida** | Hisobot yuborildi | Yashovchining javobini kuting |
| **Yopilgan** | Ish qabul qilindi | Hech narsa |

### Muddatlar

Har bir arizada ikkita muddat bor: arizani **qabul qilish** muddati va ishni **bajarish** muddati.

| Turi | Qabul qilish | Bajarish |
| --- | --- | --- |
| Avariya | 30 daqiqa | 24 soat |
| Shoshilinch | 2 soat | 24 soat |
| Oddiy | 24 soat | 72 soat |
| Rejali | 24 soat | 7 kun |

Bu — odatdagi muddatlar. Administrator ayrim muammolar uchun boshqa muddat belgilashi mumkin. Muddatning to‘rtdan biridan kam vaqt qolsa, u sariq rangda, o‘tib ketsa — qizil rangda ko‘rinadi.

### Qanday xabarlar keladi

Telegram ulangan bo‘lsa, bot sizga yozadi:

- yangi ariza tayinlanganda — manzil va tashrif vaqti bilan;
- tashrif vaqti o‘zgarganda yoki bekor qilinganda;
- ariza boshqa ustaga berilganda;
- ariza qayta ishlashga qaytarilganda yoki bekor qilinganda;
- dispetcher izoh qoldirganda.

## 2. Kirish va xavfsizlik

1. Tizim manzilini oching, administrator bergan login va parolni kiriting.
2. «Kirish» tugmasini bosing. Usta ilovasi o‘zi ochiladi.
3. «Telegramni ulash» tugmasini bosing va ochilgan botda «Start»ni bosing.

Shundan keyin ilovani botdagi «Arizalarim» tugmasi bilan oching: parol kerak bo‘lmaydi. Telegramsiz kirish 7 kun saqlanadi.

**Tilni almashtirish.** Ekran tepasidagi «RU» yoki «UZ» tugmasini bosing.

### Xavfsizlik qoidalari

- **Parol va Telegramdagi kodni hech kimga aytmang**: hamkasbga ham, «qo‘llab-quvvatlash xizmati»ga ham, administratorga ham.
- Har bir xodimning o‘z logini bor. Birovning logini bilan ishlamang.
- Telefoningizni yo‘qotsangiz, darhol administratorga xabar bering.
- Yashovchilarning telefoni va manzilidan faqat ish uchun foydalaning. Ularni shaxsiy yoki umumiy chatlarga yubormang.

15 daqiqa ichida besh marta xato qilinsa, kirish vaqtincha yopiladi. Kuting yoki administratordan blokni olib tashlashni so‘rang.

## 3. Usta ilovasi

<img src="manual/img/w-list-uz.png" alt="Ustaning faol arizalari ro‘yxati" width="320">

Tepada to‘rtta bo‘lim bor:

| Bo‘lim | Ichida nima bor |
| --- | --- |
| **Faol** | Bajarish kerak bo‘lgan arizalar: tayinlangan, bajarilayotgan, to‘xtatilgan |
| **Bajarilgan** | Topshirilgan arizalar, yashovchi javobini kutayotganlari va qaytarilganlari ham shu yerda |
| **Ombor** | Sizning hisobingizdagi material va asboblar |
| **Darslik** | Shu darslar |

Kartochkada ariza raqami, muammo, manzil, podyezd va qavat, tashrif vaqti hamda qolgan muddat ko‘rinadi. Arizani ochish uchun kartochkani bosing. Ro‘yxat har daqiqada o‘zi yangilanadi.

Ochilgan arizada yashovchining ismi va telefoni (qo‘ng‘iroq qilish uchun raqamni bosing), tavsif, yashovchi yuborgan suratlar, tarix va dalolatnomalar bor. Sariq rangdagi «Dispetcher izohi» — ishingiz haqidagi fikr, uni yashovchi ko‘rmaydi.

**Nima qilishni bilmay qoldingizmi?** Ochiq arizada «? Dars» tugmasini bosing: dars ariza ustida ochiladi, yozganlaringiz saqlanib qoladi.

## 4. Arizani bosqichma-bosqich bajarish

### 1-qadam. Qabul qilish

<img src="manual/img/w-assigned-uz.png" alt="Tayinlangan ariza va Qabul qilish tugmasi" width="320">

Xabar keldi — arizani oching, tavsifni o‘qing, suratlarni ko‘ring va **«Qabul qilish»** tugmasini bosing. Bosmaguningizcha qabul qilish muddati o‘taveradi. Avariya arizasini darhol qabul qiling: 10 daqiqadan keyin dispetcherga ogohlantirish boradi.

**Arizani ola olmaysizmi?** «Rad etish» tugmasini bosing va sababini tanlang.

<img src="manual/img/w-decline-uz.png" alt="Rad etish sababini tanlash" width="320">

Tizim boshqa ustani tanlaydi, dispetcher esa xabar oladi. Rad etish faqat yo‘lga chiqquncha mumkin. «Yo‘lga chiqdim» bosilgandan keyin arizani to‘xtating va dispetcherga qo‘ng‘iroq qiling, u arizani boshqa ustaga beradi.

### 2-qadam. Ish borishini belgilash

| Tugma | Qachon bosiladi | Yashovchi nimani ko‘radi |
| --- | --- | --- |
| **«Yo‘lga chiqdim»** | Yashovchi tomon yo‘lga chiqqanda | Usta yo‘lga chiqqani haqida xabar |
| **«Joyidaman»** | Manzilga yetib kelganda | Ariza tarixida belgi |
| **«Ishni boshladim»** | Ishga kirishganda | Ariza tarixida belgi |

Tugmalarni aynan o‘sha paytda bosing. Ular bo‘yicha hisobotlarda ish vaqti hisoblanadi, yashovchi esa sizni qachon kutishni biladi. Keraksiz qadamni o‘tkazib yuborish mumkin, lekin kun oxirida hammasini birdaniga bosmang.

### 3-qadam. Suratlar

<img src="manual/img/w-inprogress-uz.png" alt="Bajarilayotgan ariza" width="320">

- **«Suratlar (oldin)»** — biror narsaga tegishdan avval oling. Yashovchi nosozlik sizdan keyin paydo bo‘ldi desa, surat sizni himoya qiladi.
- **«Suratlar (keyin)»** — majburiy. Usiz hisobot yuborilmaydi.

«Rasm qo‘shish» tugmasi kamera yoki galereyani ochadi, bir martada 5 tagacha surat tanlash mumkin. Faqat ish joyini suratga oling. Odamlar, hujjatlar va yashovchining shaxsiy buyumlari kadrga tushmasin.

### To‘xtatish

Ishni hozir tugatib bo‘lmasa, **«To‘xtatish»** tugmasini bosing va sababini tanlang.

<img src="manual/img/w-pause-uz.png" alt="To‘xtatish sababini tanlash" width="320">

| Sabab | Bajarish muddati |
| --- | --- |
| Xonadonga kirish imkoni yo‘q | To‘xtaydi |
| Pudratchi yoki ta’minotchi kerak | To‘xtaydi |
| Rahbariyat kelishuvi kerak | To‘xtaydi |
| Material kerak | **Davom etadi** |
| Boshqa mutaxassis kerak | **Davom etadi** |
| Boshqa sabab | **Davom etadi** |

Sababni yashovchi ham ko‘radi, shuning uchun haqiqiy sababni tanlang. Izohda aynan nima kerakligini yozing: «oshxonaga smesitel, 2 teshikli». Dispetcher sabab va izohingiz bilan xabar oladi. Material yoki boshqa mutaxassis kerak bo‘lsa, qo‘ng‘iroq ham qiling: muddat o‘tyapti.

Ishni davom ettirish mumkin bo‘lganda «Davom ettirish» tugmasini bosing.

### 4-qadam. Hisobot

<img src="manual/img/w-report-uz.png" alt="Usta hisoboti: materiallar va izoh" width="320">

1. «Suratlar (keyin)» bo‘limiga surat yuklang.
2. «Hisobot yuborish» tugmasini bosing — shakl ochiladi.
3. Xizmat pullik bo‘lsa, **«Yakuniy summa, so‘m»**ni tekshiring.
4. Qancha material ishlatganingizni kiriting. U sizning hisobingizdan yechiladi.
5. «Bajarilgan ish haqida izoh»ga nima qilganingizni yozing: «Qistirma va shlangni almashtirdim, tekshirdim — quruq». Bu matn dalolatnomaga tushadi.
6. «Hisobot yuborish» tugmasini yana bir marta bosing.

> **Yuborishdan oldin tekshiring.** Hisobot darhol yashovchiga boradi, uni o‘zingiz tuzata olmaysiz. Summa yoki materialda xato qilsangiz, dispetcherga qo‘ng‘iroq qiling.

### Keyin nima bo‘ladi

- Yashovchi «✅ Qabul qilaman» tugmasini bosdi — ariza yopildi.
- Yashovchi izoh yozdi — ariza dispetcherga qaytadi. U arizani sizga yana yuborsa, xabar keladi. Yangi hisobotda **faqat qo‘shimcha** ishlatilgan materialni ko‘rsating: avvalgisi allaqachon yechilgan.
- Yashovchi 72 soat javob bermadi — ariza o‘zi yopiladi.

### Pullik ariza

Yashovchi ariza berayotganda narxni ko‘rgan. Narx ko‘k ramkada yozilgan.

- Qat’iy narx hisobotga o‘zi qo‘yiladi.
- Narx «…dan» deb ko‘rsatilgan bo‘lsa, ishni ko‘ring, yashovchiga yakuniy narxni **ish boshlanishidan oldin** ayting va faqat roziligi bilan boshlang.
- Pulni qanday olishni kompaniyangiz belgilaydi. To‘lovni tizimda dispetcher belgilaydi.

## 5. Material va asboblar

<img src="manual/img/w-stock-uz.png" alt="Ustaning Ombor bo‘limi" width="320">

Ombordan olgan hamma narsangiz **«Ombor»** bo‘limida sizning hisobingizda turadi. Material hisobotda ko‘rsatilganda yoki omborga qaytarilganda hisobingizdan chiqadi. Asbob qaytarib olinmaguncha sizda turadi.

**Qoidalar**

- Material oldingizmi — bo‘limda paydo bo‘lganini tekshiring.
- Hisobotda qancha ishlatgan bo‘lsangiz, shuncha yozing. Hisobingizdagidan ko‘pini tizim yechmaydi.
- Kasr miqdorni vergul bilan yozing: `2,5`.
- Haftada bir marta bo‘limni sumkangizdagi narsalar bilan solishtiring.

**Skanerlash.** Hisobotda «Materialni skanerlash» tugmasini bosing va kamerani shtrix-kod yoki QR yorliqqa tuting: har bir skan bitta dona qo‘shadi. Kamera o‘qimasa, «Suratdan o‘qish»ni tanlang yoki kodni qo‘lda kiriting.

**Boshqa firma.** Hisobingizda Ceresit germetigi turibdi, qo‘lingizda esa Soudalmi? Ishlatganingizni skanerlang. Tizim uni hisobdagisining o‘rniga yozishni taklif qiladi — «O‘rniga ishlatdim» tugmasini bosing. Hisob o‘zi to‘g‘rilanadi.

**«Bu nima?»** «Ombor» bo‘limidagi «Kodni skanerlash» tugmasi mahsulot nomini va sizda qancha borligini, asbob uchun esa raqamini va kimda ekanini ko‘rsatadi.

## 6. Usta uchun eslatma

> 1. Ariza keldi, o‘qidim — **«Qabul qilish»**. Avariya bo‘lsa — darhol.
> 2. Yo‘lga chiqdim — **«Yo‘lga chiqdim»**. Yetib keldim — **«Joyidaman»**. Boshladim — **«Ishni boshladim»**.
> 3. **«Suratlar (oldin)».**
> 4. Tugata olmayman — haqiqiy sabab bilan **«To‘xtatish»**. Material kerak bo‘lsa, dispetcherga qo‘ng‘iroq ham.
> 5. Tugatdim, joyni tozaladim — **«Suratlar (keyin)».**
> 6. **«Hisobot yuborish»**: summa, materiallar, nima qilganim.
> 7. Kod va parol — hech kimga.

## 7. Muammo chiqsa

**Yashovchi eshikni ochmayapti.** Unga qo‘ng‘iroq qiling. Javob bo‘lmasa, «Xonadonga kirish imkoni yo‘q» sababi bilan to‘xtating: muddat to‘xtaydi. Yangi vaqtni dispetcher kelishadi.

**Material yetmadi.** «Material kerak» sababi bilan to‘xtating va dispetcherga qo‘ng‘iroq qiling: muddat o‘taveradi.

**Yashovchi summaga rozi emas.** Bahslashmang, dispetcherga qo‘ng‘iroq qiling.

**Hisobotda material miqdorini xato yozdingiz.** Dispetcherga ayting: u hisobingizdagi qoldiqni to‘g‘rilaydi.

**Kasal bo‘lib qoldingiz.** Dispetcherga qo‘ng‘iroq qiling va nima qilingani, nima qolganini ayting. Boshlangan arizani ham u boshqa ustaga bera oladi.

| Xabar | Nima qilish kerak |
| --- | --- |
| «Login yoki parol noto‘g‘ri» | Tekshirib, qayta kiriting. 5 ta xatodan keyin kirish vaqtincha yopiladi |
| «Seans tugadi — qaytadan kiring.» | 7 kun o‘tgan yoki parol almashtirilgan. Qaytadan kiring |
| «Avval “keyin” suratini yuklang» | «Suratlar (keyin)» bo‘limiga surat yuklang |
| «Yakuniy summani kiriting» | Pullik ariza: hisobotda summani yozing |
| «Bu material sizda ro‘yxatda yo‘q — dispetcherga ayting.» | Material sizga hisobda berilmagan. Dispetcherga ayting |

**Xabarlar kelmayapti.** Telegram ulanganmi? Bot to‘xtatilmaganmi, ovozi o‘chirilmaganmi?

**Yordam so‘rayapsizmi?** Ariza raqamini, nima qilganingizni va xabarning aniq matnini yozing. Parol va kodlarni yubormang.

## 8. O‘zingizni tekshiring

O‘quv ma’lumotlarida mashq qiling, haqiqiy arizalarda emas: yashovchilarga haqiqiy xabarlar boradi.

1. Arizani qabul qiling, barcha qadamlardan o‘ting, surat yuklang va hisobot yuboring.
2. Arizani «Material kerak» sababi bilan to‘xtating va davom ettiring.
3. «Ombor» bo‘limidan sizda qaysi asbob borligini toping.

<details>
<summary>Savol va javoblar</summary>

- **Nimasiz hisobot yuborilmaydi?** «Suratlar (keyin)»siz, pullik arizada esa summasiz ham.
- **Qaysi sabab bilan to‘xtatilsa, muddat o‘taveradi?** «Material kerak», «Boshqa mutaxassis kerak», «Boshqa sabab».
- **Qachondan keyin rad etib bo‘lmaydi?** «Yo‘lga chiqdim» bosilgandan keyin.
- **Dispetcher izohini kim ko‘radi?** Usta va kabinet xodimlari, yashovchi ko‘rmaydi.

</details>
