// Package i18n holds bot and notification texts in Uzbek (Latin) and Russian.
// Uzbek texts must be reviewed by a native speaker before launch.
package i18n

import (
	"fmt"
	"sort"
	"sync/atomic"
)

const (
	UZ = "uz"
	RU = "ru"
)

var messages = map[string]map[string]string{
	"choose_lang":              {UZ: "Tilni tanlang / Выберите язык", RU: "Tilni tanlang / Выберите язык"},
	"privacy_ask":              {UZ: "Davom etishdan oldin shaxsiy ma’lumotlarni qayta ishlash siyosati bilan tanishing. «Qabul qilaman» tugmasini bosib, siz ismingiz, telefon raqamingiz va xonadoningiz haqidagi ma’lumotlar arizalarni bajarish uchun qayta ishlanishiga rozilik bildirasiz.", RU: "Прежде чем продолжить, ознакомьтесь с политикой обработки персональных данных. Нажимая «Принимаю», вы соглашаетесь на обработку имени, номера телефона и данных о помещении для выполнения ваших заявок."},
	"btn_privacy_read":         {UZ: "📄 Siyosatni o‘qish", RU: "📄 Прочитать политику"},
	"btn_privacy_accept":       {UZ: "✅ Qabul qilaman", RU: "✅ Принимаю"},
	"btn_privacy_revoke":       {UZ: "Rozilikni qaytarib olish", RU: "Отозвать согласие"},
	"btn_privacy_revoke_yes":   {UZ: "Ha, qaytarib olaman", RU: "Да, отозвать"},
	"privacy_revoke_ask":       {UZ: "Rozilikni qaytarib olsangiz, ilova yopiladi: arizalarni faqat telefon orqali berish mumkin bo‘ladi. Davom etamizmi?", RU: "Если отозвать согласие, приложение закроется: подать заявку можно будет только по телефону. Продолжить?"},
	"privacy_revoked":          {UZ: "Rozilik qaytarib olindi. Yana foydalanish uchun /start yuboring va siyosatni qabul qiling. Ma’lumotlaringizni o‘chirish uchun boshqaruv kompaniyasiga murojaat qiling.", RU: "Согласие отозвано. Чтобы снова пользоваться приложением, отправьте /start и примите политику. Чтобы удалить данные, обратитесь в управляющую компанию."},
	"privacy_status":           {UZ: "Siz shaxsiy ma’lumotlarni qayta ishlash siyosatini qabul qilgansiz.", RU: "Вы приняли политику обработки персональных данных."},
	"staff_privacy_revoked":    {UZ: "🔏 Yashovchi shaxsiy ma’lumotlarni qayta ishlashga rozilikni qaytarib oldi: %s. Ma’lumotlar qonunda belgilangan tartibda yo‘q qilinishi kerak.", RU: "🔏 Житель отозвал согласие на обработку персональных данных: %s. Данные нужно уничтожить в порядке, установленном законом."},
	"ask_contact":              {UZ: "Ro‘yxatdan o‘tish uchun telefon raqamingizni yuboring.", RU: "Для регистрации отправьте свой номер телефона."},
	"btn_contact":              {UZ: "📱 Raqamni yuborish", RU: "📱 Отправить номер"},
	"contact_not_own":          {UZ: "Iltimos, o‘zingizning raqamingizni yuboring.", RU: "Пожалуйста, отправьте свой собственный номер."},
	"registered":               {UZ: "Rahmat! Endi ilovani oching va xonadoningizning kadastr raqamini kiriting.", RU: "Спасибо! Откройте приложение и введите кадастровый номер квартиры."},
	"open_app_text":            {UZ: "Arizalar va xizmatlar — ilovada:", RU: "Заявки и сервисы — в приложении:"},
	"btn_open_app":             {UZ: "Ilovani ochish", RU: "Открыть приложение"},
	"req_created":              {UZ: "№%d ariza qabul qilindi: %s", RU: "Заявка №%d принята: %s"},
	"req_assigned":             {UZ: "№%d ariza: usta tayinlandi — %s.", RU: "Заявка №%d: назначен мастер — %s."},
	"req_en_route":             {UZ: "№%d ariza: usta sizga yo‘lga chiqdi.", RU: "Заявка №%d: мастер выехал к вам."},
	"req_paused":               {UZ: "№%d ariza vaqtincha to‘xtatildi: %s", RU: "Заявка №%d приостановлена: %s"},
	"req_resident_review":      {UZ: "№%d ariza bajarildi. Iltimos, ishni tasdiqlang.", RU: "Заявка №%d выполнена. Пожалуйста, подтвердите работу."},
	"req_resident_review_paid": {UZ: "№%d ariza bajarildi. To‘lov summasi: %s. Iltimos, ishni tasdiqlang.", RU: "Заявка №%d выполнена. Сумма к оплате: %s. Пожалуйста, подтвердите работу."},
	"payment_due":              {UZ: "№%d ariza bo‘yicha to‘lov: %s. Quyidagi tugma orqali to‘lang.", RU: "Оплата по заявке №%d: %s. Оплатите по кнопке ниже."},
	"payment_due_offline":      {UZ: "№%d ariza bo‘yicha to‘lov: %s. To‘lov usulini dispetcher aytadi.", RU: "Оплата по заявке №%d: %s. Способ оплаты подскажет диспетчер."},
	"payment_received":         {UZ: "№%d ariza bo‘yicha to‘lov qabul qilindi. Rahmat!", RU: "Оплата по заявке №%d получена. Спасибо!"},
	"btn_pay_payme":            {UZ: "Payme orqali to‘lash", RU: "Оплатить через Payme"},
	"btn_pay_click":            {UZ: "Click orqali to‘lash", RU: "Оплатить через Click"},
	"stock_low":                {UZ: "📦 Omborda kam qoldi: %s — %s (minimum %s).", RU: "📦 На складе заканчивается: %s — %s (минимум %s)."},
	"stock_low_complex":        {UZ: "📦 %s TJM omborida kam qoldi: %s — %s (minimum %s).", RU: "📦 На складе ЖК %s заканчивается: %s — %s (минимум %s)."},
	"req_visit":                {UZ: "№%d ariza: usta %s keladi.", RU: "Заявка №%d: мастер придёт %s."},
	"req_visit_planned":        {UZ: "№%d ariza: usta %s %s keladi.", RU: "Заявка №%d: мастер %s придёт %s."},
	"req_visit_moved":          {UZ: "№%d ariza: tashrif %s ga ko‘chirildi. Usta — %s.", RU: "Заявка №%d: визит перенесён на %s. Мастер — %s."},
	"req_visit_cancelled":      {UZ: "№%d ariza: %s dagi tashrif bekor qilindi. Dispetcher yangi vaqtni kelishib oladi.", RU: "Заявка №%d: визит %s отменён. Диспетчер согласует новое время."},
	"staff_assigned_visit":     {UZ: "Sizga №%d ariza tayinlandi — tashrif %s.\n%s\n📍 %s", RU: "Вам назначена заявка №%d — визит %s.\n%s\n📍 %s"},
	"staff_visit_moved":        {UZ: "№%d ariza: tashrif %s ga ko‘chirildi.\n📍 %s", RU: "Заявка №%d: визит перенесён на %s.\n📍 %s"},
	"staff_visit_cancelled":    {UZ: "№%d ariza: %s dagi tashrif jadvaldan olindi.", RU: "Заявка №%d: визит %s снят с расписания."},
	"staff_unassigned":         {UZ: "№%d ariza boshqa ustaga berildi — u sizning jadvalingizdan olindi.", RU: "Заявка №%d передана другому мастеру и снята с вашего расписания."},
	"staff_autoplan_failed":    {UZ: "№%d arizani avtomatik rejalashtirib bo‘lmadi: %s. Qo‘lda rejalashtiring.", RU: "Заявку №%d не удалось запланировать автоматически: %s. Запланируйте вручную."},
	"staff_visit":              {UZ: "№%d ariza: tashrif %s.\n📍 %s", RU: "Заявка №%d: визит %s.\n📍 %s"},
	"incident_until":           {UZ: "Taxminiy tugash vaqti: %s", RU: "Ожидаемое окончание: %s"},
	"incident_resolved":        {UZ: "✅ Muammo bartaraf etildi: %s", RU: "✅ Проблема устранена: %s"},
	"follow_done":              {UZ: "Siz qo‘shilgan №%d ariza bajarildi: %s", RU: "Заявка №%d, к которой вы присоединились, выполнена: %s"},
	"follow_cancelled":         {UZ: "Siz qo‘shilgan №%d ariza bekor qilindi: %s", RU: "Заявка №%d, к которой вы присоединились, отменена: %s"},
	"btn_choose_time":          {UZ: "🕑 Qulay vaqtni tanlash", RU: "🕑 Выбрать удобное время"},
	"staff_asap":               {UZ: "Yashovchi №%d ariza bo‘yicha imkon qadar tezroq kelishni so‘radi.", RU: "Житель просит прийти по заявке №%d как можно скорее."},
	"staff_slot":               {UZ: "Yashovchi №%d ariza uchun vaqt tanladi: %s", RU: "Житель выбрал время по заявке №%d: %s"},
	"btn_accept":               {UZ: "✅ Qabul qilaman", RU: "✅ Принять"},
	"btn_reject":               {UZ: "Izohim bor", RU: "Есть замечания"},
	"rate_ask":                 {UZ: "Ishni 1 dan 5 gacha baholang:", RU: "Оцените работу от 1 до 5:"},
	"rate_low_ask":             {UZ: "Nima yoqmadi? Sababni tanlang — rahbariyatga yetkazamiz.", RU: "Что не так? Выберите причину — передадим руководству."},
	"low_rating_thanks":        {UZ: "Rahmat, rahbariyatga yetkazdik.", RU: "Спасибо, передали руководству."},
	"req_reopened":             {UZ: "№%d ariza qayta ishga qaytarildi. Dispetcher siz bilan bog‘lanadi.", RU: "Заявка №%d снова в работе. Диспетчер свяжется с вами."},
	"staff_low_rating":         {UZ: "🙁 %d⭐ — №%d ariza: %s", RU: "🙁 Оценка %d⭐ по заявке №%d: %s"},
	"staff_reopened":           {UZ: "🔁 №%d ariza yashovchi tomonidan qayta ochildi (%d⭐): %s", RU: "🔁 Житель вернул заявку №%d в работу (%d⭐): %s"},
	"invite_used":              {UZ: "👥 %s taklifingiz bo‘yicha %s ga kirish oldi (%s).", RU: "👥 %s получил(а) доступ к %s (%s) по вашему приглашению."},
	"invite_accepted":          {UZ: "✅ Sizga %s ga kirish ochildi. Arizalarni ilovada qoldiring.", RU: "✅ Вам открыт доступ к %s. Заявки — в приложении."},
	"invite_invalid":           {UZ: "Taklif havolasi eskirgan yoki ishlatilgan. Egasidan yangisini so‘rang.", RU: "Ссылка-приглашение устарела или уже использована. Попросите у владельца новую."},
	"invite_need_phone":        {UZ: "Kirishni olish uchun telefon raqamingizni yuboring.", RU: "Чтобы получить доступ, отправьте свой номер телефона."},
	"role_family":              {UZ: "oila a’zosi", RU: "член семьи"},
	"role_tenant":              {UZ: "ijarachi", RU: "арендатор"},
	"thanks_rating":            {UZ: "Bahoingiz uchun rahmat!", RU: "Спасибо за оценку!"},
	"req_closed":               {UZ: "№%d ariza yopildi. Rahmat!", RU: "Заявка №%d закрыта. Спасибо!"},
	"req_cancelled":            {UZ: "№%d ariza bekor qilindi.", RU: "Заявка №%d отменена."},
	"req_cancelled_reason":     {UZ: "№%d ariza bekor qilindi. Sabab: %s", RU: "Заявка №%d отменена. Причина: %s"},
	"verify_approved":          {UZ: "Xonadoningiz tasdiqlandi. Endi barcha imkoniyatlar ochiq.", RU: "Ваше помещение подтверждено. Теперь доступны все функции."},
	"verify_rejected":          {UZ: "Xonadonni tasdiqlab bo‘lmadi: %s", RU: "Не удалось подтвердить помещение: %s"},
	"access_revoked":           {UZ: "Boshqaruv kompaniyasi sizning %s ga kirishingizni yopdi. Agar bu xato bo‘lsa, dispetcherga qo‘ng‘iroq qiling.", RU: "Управляющая компания закрыла вам доступ к помещению: %s. Если это ошибка, позвоните диспетчеру."},
	"account_blocked":          {UZ: "Boshqaruv kompaniyasi ilovaga kirishingizni yopdi. Savollar bo‘lsa, dispetcherga qo‘ng‘iroq qiling.", RU: "Управляющая компания закрыла вам доступ к приложению. По вопросам звоните диспетчеру."},
	"account_unblocked":        {UZ: "Ilovaga kirishingiz qayta ochildi. Davom etish uchun /start yuboring.", RU: "Доступ к приложению снова открыт. Чтобы продолжить, отправьте /start."},
	"action_failed":            {UZ: "Amalni bajarib bo‘lmadi. Ilovani oching.", RU: "Не удалось выполнить действие. Откройте приложение."},

	"staff_menu_worker":    {UZ: "Siz xodim sifatida kirdingiz: %s.\nTayinlangan arizalar haqida xabarlar shu yerga keladi.", RU: "Вы вошли как сотрудник: %s.\nУведомления о назначенных заявках будут приходить сюда."},
	"staff_menu_manager":   {UZ: "Siz xodim sifatida kirdingiz: %s.\nAvariya, hisobot va qaytarilgan arizalar haqida xabarlar shu yerga keladi.", RU: "Вы вошли как сотрудник: %s.\nУведомления об авариях, отчётах и возвратах будут приходить сюда."},
	"btn_open_worker":      {UZ: "Arizalarim", RU: "Мои заявки"},
	"btn_open_cabinet":     {UZ: "Dispetcher kabineti", RU: "Кабинет диспетчера"},
	"lang_saved":           {UZ: "Til saqlandi.", RU: "Язык сохранён."},
	"staff_linked":         {UZ: "Telegram xodim hisobingizga bog‘landi.", RU: "Telegram привязан к вашему аккаунту сотрудника."},
	"staff_login_code":     {UZ: "Kabinetga kirish kodi: %s\nKod %d daqiqa amal qiladi. Uni hech kimga aytmang.\nAgar siz kirmayotgan bo‘lsangiz, kimdir parolingizni biladi — darhol administratorga ayting.", RU: "Код для входа в кабинет: %s\nДействует %d минут. Никому его не сообщайте.\nЕсли входите не вы, кто-то знает ваш пароль — сразу скажите администратору."},
	"staff_telegram_bound": {UZ: "🔐 %s xodim hisobiga Telegram bog‘landi: %s. Agar bu begona odam bo‘lsa, «Xodimlar» bo‘limida uni uzing va parolni almashtiring.", RU: "🔐 К учётной записи «%s» привязан Telegram: %s. Если это чужой аккаунт, отвяжите его в разделе «Сотрудники» и смените пароль."},
	"staff_link_invalid":   {UZ: "Havola eskirgan yoki noto‘g‘ri.", RU: "Ссылка устарела или неверна."},
	"staff_assigned":       {UZ: "Sizga №%d ariza tayinlandi.\n%s\n📍 %s", RU: "Вам назначена заявка №%d.\n%s\n📍 %s"},
	"staff_new_emergency":  {UZ: "🚨 Yangi avariya arizasi №%d.\n%s\n📍 %s", RU: "🚨 Новая аварийная заявка №%d.\n%s\n📍 %s"},
	"staff_report_phone":   {UZ: "№%d ariza bajarildi (usta %s). Yashovchi Telegramda emas — qo‘ng‘iroq qiling va arizani yoping.", RU: "Заявка №%d выполнена (мастер %s). Житель не в Telegram — позвоните ему и закройте заявку."},
	"staff_check_remark":   {UZ: "№%d ariza bo‘yicha dispetcher izohi: %s", RU: "Замечание диспетчера по заявке №%d: %s"},
	"staff_returned":       {UZ: "№%d ariza: yashovchi izoh qoldirdi: %s", RU: "Заявка №%d возвращена жителем: %s"},
	"staff_declined":       {UZ: "№%d ariza: usta %s rad etdi: %s", RU: "Заявка №%d: мастер %s отказался: %s"},
	"staff_rework":         {UZ: "№%d ariza qayta ishlashga qaytarildi: %s", RU: "Заявка №%d возвращена на доработку: %s"},
	"staff_cancelled":      {UZ: "№%d ariza bekor qilindi.", RU: "Заявка №%d отменена."},
	"staff_overdue":        {UZ: "⚠️ №%d ariza muddati o‘tdi.", RU: "⚠️ Заявка №%d просрочена."},
	"staff_emergency_idle": {UZ: "🚨 Avariya arizasi №%d 10 daqiqadan beri qabul qilinmadi.", RU: "🚨 Аварийная заявка №%d не принята уже 10 минут."},
	"staff_emergency_late": {UZ: "🚨 №%d avariya arizasi: hozir bo‘sh usta yo‘q, eng yaqin tashrif — %s (%s). Navbatchi ustaga qo‘ng‘iroq qiling!", RU: "🚨 Аварийная заявка №%d: свободного мастера сейчас нет, ближайший визит — %s (%s). Позвоните дежурному!"},
	"staff_paused":         {UZ: "⏸ №%d ariza to‘xtatildi (usta %s): %s", RU: "⏸ Заявка №%d на паузе (мастер %s): %s"},
	"staff_paused_running": {UZ: "Muddat davom etmoqda — ustaga yordam kerak bo‘lishi mumkin.", RU: "Срок продолжает идти — возможно, мастеру нужна помощь."},
	"staff_paused_stopped": {UZ: "Muddat to‘xtatib turilgan.", RU: "Срок остановлен."},
	"staff_verification":   {UZ: "Yangi tasdiqlash so‘rovi: kadastr %s", RU: "Новая заявка на верификацию: кадастровый номер %s"},
}

// overrides holds texts changed by the admin in the cabinet: key -> lang -> text.
var overrides atomic.Pointer[map[string]map[string]string]

// SetOverrides replaces the admin's text overrides (called at startup and after each edit).
func SetOverrides(m map[string]map[string]string) { overrides.Store(&m) }

// Keys lists every message key, sorted.
func Keys() []string {
	keys := make([]string, 0, len(messages))
	for k := range messages {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Default returns the built-in text of key in lang.
func Default(lang, key string) (string, bool) {
	m, ok := messages[key]
	if !ok {
		return "", false
	}
	return m[lang], true
}

// Verbs counts fmt verbs (%s, %d…) in a text: an override must keep the same ones in the same order.
func Verbs(s string) string {
	var out []byte
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '%' {
			if s[i+1] == '%' {
				i++
				continue
			}
			out = append(out, s[i+1])
			i++
		}
	}
	return string(out)
}

// T returns the message for key in lang (falls back to Russian, then to the key itself).
// A text changed by the admin wins over the built-in one.
func T(lang, key string, args ...any) string {
	m, ok := messages[key]
	if !ok {
		return key
	}
	s, ok := m[lang]
	if !ok {
		s = m[RU]
	}
	if o := overrides.Load(); o != nil {
		if v := (*o)[key][lang]; v != "" {
			s = v
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Lang normalizes a language code to one of the supported languages.
func Lang(code string) string {
	if code == RU {
		return RU
	}
	return UZ
}
