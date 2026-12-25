package service

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/i18n"
	"allinone/backend/internal/office"
)

// ---------- Acts of a request ----------
//
// The defect act and the act of completed work are made for every request by the database (migration 023).
// Their text comes from the request; the parts a person may correct are stored in request_acts.

const (
	ActDefect     = "defect"
	ActCompletion = "completion"
)

type RequestAct struct {
	Kind      string     `json:"kind" db:"kind"`
	Number    string     `json:"number" db:"number"`
	Date      time.Time  `json:"date" db:"doc_date"`
	Findings  string     `json:"findings" db:"findings"`
	Cause     string     `json:"cause" db:"cause"`
	Works     string     `json:"works" db:"works"`
	UpdatedAt *time.Time `json:"updatedAt" db:"updated_at"`
}

func (s *Service) requestActs(ctx context.Context, requestID int64) ([]RequestAct, error) {
	rows, _ := s.db.Query(ctx, `SELECT kind, number, doc_date::timestamp AT TIME ZONE $2 AS doc_date, COALESCE(findings, '') AS findings, COALESCE(cause, '') AS cause,
		COALESCE(works, '') AS works, updated_at FROM request_acts WHERE request_id = $1 ORDER BY kind DESC`, requestID, s.cfg.Location.String())
	return pgx.CollectRows(rows, pgx.RowToStructByName[RequestAct])
}

type ActInput struct {
	Findings string `json:"findings"`
	Cause    string `json:"cause"`
	Works    string `json:"works"`
}

// SaveAct stores the text a dispatcher or the worker wrote for an act. Empty fields fall back to the request's data.
func (s *Service) SaveAct(ctx context.Context, actor Actor, requestID int64, kind string, in ActInput) error {
	for _, f := range []*string{&in.Findings, &in.Cause, &in.Works} {
		if *f = strings.TrimSpace(*f); len([]rune(*f)) > 3000 {
			return invalid("Слишком длинный текст: до 3000 знаков в поле")
		}
	}
	tag, err := s.db.Exec(ctx, `UPDATE request_acts SET findings = $3, cause = $4, works = $5, updated_at = now(), updated_by = $6
		WHERE request_id = $1 AND kind = $2`, requestID, kind, nullStr(in.Findings), nullStr(in.Cause), nullStr(in.Works), actor.ID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

var priorityBoth = map[string]string{"emergency": "avariya / аварийная", "urgent": "shoshilinch / срочная", "normal": "oddiy / обычная", "planned": "rejali / плановая"}

var paymentRu = map[string]string{"cash": "наличные", "click": "Click", "payme": "Payme", "uzum": "Uzum", "transfer": "перечисление"}

// ActDoc builds the paper of an act.
func (s *Service) ActDoc(ctx context.Context, requestID int64, kind string) (office.Doc, error) {
	var doc office.Doc
	d, err := s.RequestDetail(ctx, requestID)
	if err != nil {
		return doc, err
	}
	var act, other *RequestAct
	for i := range d.Acts {
		if d.Acts[i].Kind == kind {
			act = &d.Acts[i]
		} else {
			other = &d.Acts[i]
		}
	}
	if act == nil {
		if kind == ActCompletion {
			return doc, invalid("Акт выполненных работ появится, когда мастер сдаст работу")
		}
		return doc, ErrNotFound
	}
	if kind == ActCompletion && d.Status != string(domain.StatusClosed) && d.Status != string(domain.StatusResidentReview) {
		return doc, invalid("Работа возвращена на доработку: акт выполненных работ будет готов после новой сдачи")
	}

	var x struct {
		cadastre, owners, responsibility *string
		started, reported, onSite        *time.Time
		reportComment, acceptedBy        *string
		before, after                    int
		unit                             *string
	}
	if err := s.db.QueryRow(ctx, `
		SELECT (SELECT a.value FROM account_ids a WHERE a.premise_id = r.premise_id AND a.kind = 'cadastre' ORDER BY length(a.value_norm), a.id LIMIT 1),
		       (SELECT string_agg(o.full_name, ', ' ORDER BY o.id) FROM premise_owners po JOIN owners o ON o.id = po.owner_id WHERE po.premise_id = r.premise_id),
		       c.responsibility,
		       (SELECT min(e.created_at) FROM request_events e WHERE e.request_id = r.id AND e.action = 'start_work'),
		       (SELECT max(e.created_at) FROM request_events e WHERE e.request_id = r.id AND e.action = 'report'),
		       (SELECT min(e.created_at) FROM request_events e WHERE e.request_id = r.id AND e.action = 'on_site'),
		       (SELECT e.comment FROM request_events e WHERE e.request_id = r.id AND e.action = 'report' ORDER BY e.id DESC LIMIT 1),
		       (SELECT e.action FROM request_events e WHERE e.request_id = r.id AND e.to_status = 'closed' ORDER BY e.id DESC LIMIT 1),
		       (SELECT count(*) FROM attachments a WHERE a.request_id = r.id AND a.kind IN ('resident', 'before'))::int,
		       (SELECT count(*) FROM attachments a WHERE a.request_id = r.id AND a.kind = 'after')::int, sv.unit
		FROM requests r LEFT JOIN catalog_nodes c ON c.id = r.catalog_node_id LEFT JOIN services sv ON sv.id = r.service_id
		WHERE r.id = $1`, requestID).Scan(&x.cadastre, &x.owners, &x.responsibility, &x.started, &x.reported, &x.onSite, &x.reportComment, &x.acceptedBy,
		&x.before, &x.after, &x.unit); err != nil {
		return doc, err
	}

	loc := s.cfg.Location
	when := func(t *time.Time) string {
		if t == nil {
			return "—"
		}
		return t.In(loc).Format("02.01.2006 15:04")
	}
	company := s.Settings(ctx).Company
	resident := orDash(deref(x.owners), orDash(deref(d.ResidentName), "—"))
	applicant := orDash(deref(d.ResidentName), deref(x.owners))
	phone := orDash(deref(d.ResidentPhone), deref(d.ContactPhone))
	if phone != "" {
		phone = "+" + phone
	}
	category := both(d.CategoryUz, d.CategoryRu)
	head := []office.Block{}
	if company.Name != "" {
		line := company.Name
		if company.STIR != "" {
			line += ", STIR / ИНН " + company.STIR
		}
		if company.Address != "" {
			line += "\n" + company.Address
		}
		head = append(head, office.Para{Text: line, Center: true})
	}
	fields := office.Fields{
		{"Ariza / Заявка", fmt.Sprintf("№%d, %s", d.ID, when(&d.CreatedAt))},
		{"Manzil / Адрес", address(d.Request, i18n.RU)},
		{"Kadastr raqami / Кадастровый номер", orDash(deref(x.cadastre), "—")},
		{"Mulkdor / Собственник", resident},
		{"Murojaat qiluvchi / Заявитель", strings.Trim(applicant+", "+phone, ", ")},
		{"Toifa / Категория", orDash(category, "—")},
	}

	if kind == ActDefect {
		payer := "boshqaruv kompaniyasi (umumiy mulk) / управляющая компания (общее имущество)"
		switch {
		case d.Paid || deref(x.responsibility) == "owner":
			payer = "mulkdor (xonadon ichi) / собственник (внутри помещения)"
		case deref(x.responsibility) == "supplier":
			payer = "resurs yetkazib beruvchi / поставщик ресурса"
		}
		fields = append(fields,
			[2]string{"Muhimlik / Срочность", priorityBoth[d.Priority]},
			[2]string{"Muddat / Срок устранения", when(&d.ResolveDeadline)},
			[2]string{"Ko‘rik vaqti / Время осмотра", when(x.onSite)},
			[2]string{"Usta / Исполнитель", orDash(deref(d.AssigneeName), "—")},
			[2]string{"Kim hisobidan / За чей счёт", payer},
			[2]string{"Suratlar / Фотографии", fmt.Sprintf("%d", x.before)})
		service := both(d.ServiceTitleUz, d.ServiceTitleRu)
		doc = office.Doc{Title: []string{"NUQSONLAR DALOLATNOMASI", "ДЕФЕКТНЫЙ АКТ"}, Number: "№ " + act.Number + " · " + act.Date.In(loc).Format("02.01.2006"),
			Blocks: append(head, fields,
				office.Para{Text: "Aniqlangan nuqsonlar / Выявленные дефекты", Bold: true}, office.Para{Text: orDash(act.Findings, orDash(d.Description, orDash(category, "—")))},
				office.Para{Text: "Sababi / Причина", Bold: true}, office.Para{Text: orDash(act.Cause, "ko‘rikda aniqlanadi / устанавливается при осмотре")},
				office.Para{Text: "Zarur ishlar / Необходимые работы", Bold: true}, office.Para{Text: orDash(act.Works, orDash(service, "nuqsonni bartaraf etish / устранение дефекта"))},
				office.Signs{{Role: "Boshqaruv kompaniyasi vakili / Представитель управляющей компании", Name: company.Director},
					{Role: "Usta / Исполнитель", Name: deref(d.AssigneeName)}, {Role: "Mulkdor (yashovchi) / Собственник (житель)", Name: strings.Trim(resident, "—")}})}
		return doc, nil
	}

	if other != nil {
		fields = append(fields, [2]string{"Nuqsonlar dalolatnomasi / Дефектный акт", "№ " + other.Number})
	}
	fields = append(fields,
		[2]string{"Usta / Исполнитель", orDash(deref(d.AssigneeName), "—")},
		[2]string{"Ish vaqti / Время работ", when(x.started) + " — " + when(x.reported)})
	work := orDash(both(d.ServiceTitleUz, d.ServiceTitleRu), orDash(category, "Nuqsonni bartaraf etish / Устранение дефекта"))
	price, total := "boshqaruv kompaniyasi hisobidan / за счёт УК", ""
	if d.Paid && d.FinalPrice != nil {
		price, total = office.Money(*d.FinalPrice), office.Money(*d.FinalPrice)
	}
	works := office.Grid{Columns: []office.GridColumn{{Title: "№", Width: 6}, {Title: "Ish nomi / Наименование работы", Width: 64}, {Title: "Summa, so‘m / Сумма, сум", Width: 30, Right: d.Paid}},
		Rows: [][]string{{"1", work, price}}}
	blocks := append(head, fields, office.Para{Text: "Bajarilgan ishlar / Выполненные работы", Bold: true}, works)
	if done := orDash(act.Works, deref(x.reportComment)); done != "" {
		blocks = append(blocks, office.Para{Text: done})
	}
	blocks = append(blocks, office.Para{Text: "Sarflangan materiallar / Израсходованные материалы", Bold: true})
	if len(d.Materials) == 0 {
		blocks = append(blocks, office.Para{Text: "Materiallar sarflanmagan / Материалы не расходовались"})
	} else {
		grid := office.Grid{Columns: []office.GridColumn{{Title: "№", Width: 6}, {Title: "Nomi / Наименование", Width: 44}, {Title: "Birlik / Ед.", Width: 10},
			{Title: "Soni / Кол-во", Width: 12, Right: true}, {Title: "Narxi / Цена", Width: 13, Right: true}, {Title: "Summa / Сумма", Width: 15, Right: true}}}
		var sum int64
		for i, m := range d.Materials {
			p := "—"
			if m.Price != nil {
				p = office.Money(*m.Price)
			}
			grid.Rows = append(grid.Rows, []string{fmt.Sprint(i + 1), materialTitle(both(&m.NameUz, &m.NameRu), m.Brand, m.Article), m.Unit, strings.Replace(fmtQty(m.Qty), ".", ",", 1), p, office.Money(m.Sum)})
			sum += m.Sum
		}
		grid.Foot = [][]string{{"", "Jami / Итого", "", "", "", office.Money(sum)}}
		blocks = append(blocks, grid, office.Para{Text: "Materiallar hisob narxida ko‘rsatilgan / Материалы указаны по учётной цене", Small: true})
	}
	if total != "" {
		pay := "to‘lanmagan / не оплачено"
		if d.PaymentStatus == "paid" {
			pay = "to‘langan / оплачено " + when(d.PaidAt)
			if m := paymentRu[deref(d.PaymentMethod)]; m != "" {
				pay += " (" + m + ")"
			}
		}
		blocks = append(blocks, office.Para{Text: "Yashovchi to‘laydi / К оплате жителем: " + total + " so‘m / сум — " + pay, Bold: true})
	}
	accepted := "Ish yashovchi tasdig‘ini kutmoqda / Работа ожидает приёмки жителем"
	switch deref(x.acceptedBy) {
	case "resident_accept":
		accepted = "Ishni yashovchi ilovada qabul qildi / Работу принял житель в приложении: " + when(d.ClosedAt)
	case "auto_close":
		accepted = "Belgilangan muddatda e’tiroz bildirilmadi / В установленный срок возражений не поступило: " + when(d.ClosedAt)
	case "close", "incident_resolved":
		accepted = "Arizani dispetcher yopdi / Заявку закрыл диспетчер: " + when(d.ClosedAt)
	default:
		if d.ClosedAt != nil {
			accepted = "Ariza yopilgan / Заявка закрыта: " + when(d.ClosedAt)
		}
	}
	if d.Rating != nil {
		accepted += fmt.Sprintf(". Baho / Оценка: %d", *d.Rating)
	}
	blocks = append(blocks, office.Para{Text: accepted}, office.Para{Text: fmt.Sprintf("Ishdan keyingi suratlar / Фотографий после работ: %d", x.after), Small: true},
		office.Signs{{Role: "Usta / Исполнитель", Name: deref(d.AssigneeName)}, {Role: "Buyurtmachi (yashovchi) / Заказчик (житель)", Name: strings.Trim(resident, "—")},
			{Role: "Boshqaruv kompaniyasi vakili / Представитель управляющей компании", Name: company.Director}})
	return office.Doc{Title: []string{"BAJARILGAN ISHLAR DALOLATNOMASI", "АКТ ВЫПОЛНЕННЫХ РАБОТ"}, Number: "№ " + act.Number + " · " + act.Date.In(loc).Format("02.01.2006"), Blocks: blocks}, nil
}

// both joins the Uzbek and the Russian text; equal or missing ones are not repeated.
func both(uz, ru *string) string {
	u, r := strings.TrimSpace(deref(uz)), strings.TrimSpace(deref(ru))
	switch {
	case u == "" || strings.EqualFold(u, r):
		return r
	case r == "":
		return u
	}
	return u + " / " + r
}

func materialTitle(name, brand, article string) string {
	if brand != "" {
		name += ", " + brand
	}
	if article != "" {
		name += ", art. " + article
	}
	return name
}

const maxActsInArchive = 1000

// ActsZip packs the acts of a period into one archive: defect acts by the date of the request, acts of work by the date of the work.
func (s *Service) ActsZip(ctx context.Context, f ReportFilter, kind string) ([]byte, error) {
	if kind != ActDefect && kind != ActCompletion {
		return nil, invalid("Укажите вид акта")
	}
	houses, _, err := s.reportScope(ctx, f)
	if err != nil {
		return nil, err
	}
	rows, _ := s.db.Query(ctx, `SELECT a.request_id, a.number FROM request_acts a JOIN requests r ON r.id = a.request_id JOIN premises p ON p.id = r.premise_id
		WHERE a.kind = $1 AND a.doc_date >= ($2 AT TIME ZONE $5)::date AND a.doc_date < ($3 AT TIME ZONE $5)::date AND ($4::bigint[] IS NULL OR p.house_id = ANY($4))
		  AND ($1 = 'defect' OR r.status IN ('closed', 'resident_review')) ORDER BY a.request_id LIMIT $6`,
		kind, f.From, f.To, houses, s.cfg.Location.String(), maxActsInArchive+1)
	type ref struct {
		ID     int64
		Number string
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, invalid("За этот период актов нет")
	}
	if len(list) > maxActsInArchive {
		return nil, invalid("За этот период больше %d актов: выберите период короче или один дом", maxActsInArchive)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, r := range list {
		doc, err := s.ActDoc(ctx, r.ID, kind)
		var v ValidationError
		if errors.As(err, &v) || errors.Is(err, ErrNotFound) {
			continue // the request changed while the archive was being made
		}
		if err != nil {
			return nil, err
		}
		data, err := doc.DOCX()
		if err != nil {
			return nil, err
		}
		w, err := z.Create(r.Number + ".docx")
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------- Waybills ----------

var docTitles = map[string][2]string{
	"receipt":  {"KIRIM YUK XATI", "ПРИХОДНАЯ НАКЛАДНАЯ"},
	"issue":    {"CHIQIM YUK XATI", "РАСХОДНАЯ НАКЛАДНАЯ (ВЫДАЧА)"},
	"return":   {"QAYTARISH YUK XATI", "НАКЛАДНАЯ НА ВОЗВРАТ"},
	"transfer": {"ICHKI KO‘CHIRISH YUK XATI", "НАКЛАДНАЯ НА ПЕРЕМЕЩЕНИЕ"},
	"writeoff": {"HISOBDAN CHIQARISH DALOLATNOMASI", "АКТ СПИСАНИЯ МАТЕРИАЛОВ"},
	"adjust":   {"INVENTARIZATSIYA DALOLATNOMASI", "АКТ ИНВЕНТАРИЗАЦИИ (РАСХОЖДЕНИЯ)"},
	"regrade":  {"ALMASHTIRISH DALOLATNOMASI", "АКТ ПЕРЕСОРТА"},
}

// StockDocPaper builds the paper of a warehouse document.
func (s *Service) StockDocPaper(ctx context.Context, id int64, sc Scope) (office.Doc, error) {
	d, err := s.StockDoc(ctx, id, sc)
	if err != nil {
		return office.Doc{}, err
	}
	company := s.Settings(ctx).Company
	wh := func(name *string) string {
		if name == nil {
			return "Umumiy ombor / Общий склад"
		}
		return "Ombor / Склад ЖК " + *name
	}
	day, _ := time.Parse("2006-01-02", d.Date)
	from, to := wh(d.ComplexName), ""
	switch d.Kind {
	case "receipt":
		from, to = orDash(deref(d.Counterparty), "—"), wh(d.ComplexName)
		if st := deref(d.CounterpartySTIR); st != "" {
			from += ", STIR / ИНН " + st
		}
	case "issue":
		to = deref(d.HolderName)
	case "return":
		from, to = deref(d.HolderName), wh(d.ComplexName)
	case "transfer":
		to = wh(d.ToComplexName)
	default:
		if d.HolderName != nil {
			from = "Usta hisobida / На руках: " + *d.HolderName
		}
	}
	blocks := []office.Block{}
	if company.Name != "" {
		line := company.Name
		if company.STIR != "" {
			line += ", STIR / ИНН " + company.STIR
		}
		blocks = append(blocks, office.Para{Text: line, Center: true})
	}
	fields := office.Fields{}
	if to != "" {
		fields = append(fields, [2]string{"Kimdan / От кого", from}, [2]string{"Kimga / Кому", to})
	} else {
		fields = append(fields, [2]string{"Joy / Место хранения", from})
	}
	if b := deref(d.Basis); b != "" {
		fields = append(fields, [2]string{"Asos / Основание", b})
	}
	if c := deref(d.Comment); c != "" {
		fields = append(fields, [2]string{"Izoh / Комментарий", c})
	}
	grid := office.Grid{}
	name := "Nomi / Наименование"
	var sum int64
	qty := func(v float64) string { return strings.Replace(fmtQty(v), ".", ",", 1) }
	if d.Kind == "regrade" {
		grid.Columns = []office.GridColumn{{Title: "№", Width: 6}, {Title: "Hisobda / Числилось", Width: 37}, {Title: "Amalda / Фактически", Width: 37}, {Title: "Birlik / Ед.", Width: 9}, {Title: "Soni / Кол-во", Width: 11, Right: true}}
	} else {
		grid.Columns = []office.GridColumn{{Title: "№", Width: 6}, {Title: name, Width: 46}, {Title: "Birlik / Ед.", Width: 9}, {Title: "Soni / Кол-во", Width: 12, Right: true},
			{Title: "Narxi / Цена", Width: 12, Right: true}, {Title: "Summa / Сумма", Width: 15, Right: true}}
	}
	for i, it := range d.Items {
		title := materialTitle(both(&it.NameUz, &it.NameRu), it.Brand, it.Article)
		if r := deref(it.Requests); r != "" {
			title += "\nAriza / Заявка: " + r
		}
		if d.Kind == "regrade" {
			grid.Rows = append(grid.Rows, []string{fmt.Sprint(i + 1), title, both(it.PairUz, it.PairRu), it.Unit, qty(it.Qty)})
			continue
		}
		p := "—"
		if it.Price != nil {
			p = office.Money(*it.Price)
		}
		grid.Rows = append(grid.Rows, []string{fmt.Sprint(i + 1), title, it.Unit, qty(it.Qty), p, office.Money(it.Sum)})
		sum += it.Sum
	}
	if d.Kind != "regrade" {
		grid.Foot = [][]string{{"", "Jami, so‘m / Итого, сум", "", "", "", office.Money(sum)}}
	}
	blocks = append(blocks, fields, grid)
	signs := office.Signs{{Role: "Topshirdi / Отпустил", Name: ""}, {Role: "Qabul qildi / Получил", Name: ""}}
	switch d.Kind {
	case "issue":
		signs[1].Name = to
	case "return":
		signs[0].Name = from
	case "writeoff", "adjust", "regrade":
		signs = office.Signs{{Role: "Moddiy javobgar / Материально ответственный", Name: deref(d.HolderName)}, {Role: "Komissiya a’zosi / Член комиссии"}, {Role: "Komissiya a’zosi / Член комиссии"}}
	}
	signs = append(signs, office.Sign{Role: "Tasdiqlayman / Утверждаю", Name: company.Director})
	t := docTitles[d.Kind]
	return office.Doc{Title: []string{t[0], t[1]}, Number: "№ " + d.Number + " · " + day.Format("02.01.2006"), Blocks: append(blocks, signs)}, nil
}
