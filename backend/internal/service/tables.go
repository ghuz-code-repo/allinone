package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"allinone/backend/internal/office"
)

// ---------- Table reports ----------
//
// Every report is a set of tables with typed columns: the cabinet shows them as they are and Excel gets the same data.

type Table struct {
	Title   string          `json:"title"`
	Columns []office.Column `json:"columns"`
	Rows    [][]any         `json:"rows"`
	Totals  []any           `json:"totals"`
	Note    string          `json:"note,omitempty"`
	// RowIDs name the object of each row (a request, a worker …), so the cabinet can open it.
	RowKind string  `json:"rowKind,omitempty"` // request | staff | doc
	RowIDs  []int64 `json:"rowIds,omitempty"`
}

type TableReport struct {
	Kind   string  `json:"kind"`
	Title  string  `json:"title"`
	From   string  `json:"from,omitempty"` // YYYY-MM-DD, inclusive
	To     string  `json:"to,omitempty"`
	Tables []Table `json:"tables"`
}

// XLSX writes the report as a workbook, one sheet per table.
func (r TableReport) XLSX(loc *time.Location) ([]byte, error) {
	sheets := make([]office.Sheet, 0, len(r.Tables))
	for _, t := range r.Tables {
		title := []string{t.Title}
		if r.From != "" {
			title = append(title, "Период: "+ruDay(r.From)+" — "+ruDay(r.To))
		}
		sheets = append(sheets, office.Sheet{Name: t.Title, Title: title, Columns: t.Columns, Rows: t.Rows, Totals: t.Totals, Note: t.Note})
	}
	return office.XLSX(sheets, loc)
}

func ruDay(iso string) string {
	d, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return d.Format("02.01.2006")
}

// tcol describes a column; total columns are summed up in the last row.
type tcol struct {
	key, title, typ string
	total           bool
}

// queryTable runs a query whose columns match cols; with rowKind set the first column of the result is the row id.
// Numbers must be cast in SQL (bigint, float8), so that they arrive as plain Go values.
func (s *Service) queryTable(ctx context.Context, title, rowKind string, cols []tcol, sql string, args ...any) (Table, error) {
	t := Table{Title: title, RowKind: rowKind, Rows: [][]any{}}
	for _, c := range cols {
		t.Columns = append(t.Columns, office.Column{Key: c.key, Title: c.title, Type: c.typ})
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return t, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := rows.Values()
		if err != nil {
			return t, err
		}
		if rowKind != "" {
			id, _ := v[0].(int64)
			t.RowIDs = append(t.RowIDs, id)
			v = v[1:]
		}
		if len(v) != len(cols) {
			return t, fmt.Errorf("report %q: %d values for %d columns", title, len(v), len(cols))
		}
		t.Rows = append(t.Rows, v)
	}
	t.sum(cols)
	return t, rows.Err()
}

func (t *Table) sum(cols []tcol) {
	found := false
	totals := make([]any, len(cols))
	for i, c := range cols {
		if !c.total {
			continue
		}
		found = true
		var n int64
		var f float64
		isFloat := false
		for _, r := range t.Rows {
			switch x := r[i].(type) {
			case int64:
				n += x
			case int32:
				n += int64(x)
			case int:
				n += int64(x)
			case float64:
				f += x
				isFloat = true
			}
		}
		if isFloat {
			totals[i] = math.Round((f+float64(n))*1000) / 1000
		} else {
			totals[i] = n
		}
	}
	if found && len(t.Rows) > 0 {
		if totals[0] == nil {
			totals[0] = "Итого"
		}
		t.Totals = totals
	}
}

// TableFilter extends the period and house filter of the reports.
type TableFilter struct {
	ReportFilter
	StaffID   int64
	Warehouse string // stock report: "" all, "0" the common one, "N" of a complex, "hands"
}

func (s *Service) period(f ReportFilter) (from, to string) {
	return f.From.In(s.cfg.Location).Format("2006-01-02"), f.To.Add(-time.Second).In(s.cfg.Location).Format("2006-01-02")
}

// TableReport builds one of the reports by its name.
func (s *Service) TableReport(ctx context.Context, kind string, f TableFilter) (TableReport, error) {
	rep := TableReport{Kind: kind, Tables: []Table{}}
	rep.From, rep.To = s.period(f.ReportFilter)
	houses, complexes, err := s.reportScope(ctx, f.ReportFilter)
	if err != nil {
		return rep, err
	}
	switch kind {
	case "requests":
		rep.Title = "Отчёт по заявкам"
		rep.Tables, err = s.requestsTables(ctx, f, houses)
	case "works":
		rep.Title = "Отчёт о выполненных работах"
		rep.Tables, err = s.worksTables(ctx, f, houses)
	case "materials":
		rep.Title = "Использованные расходники"
		rep.Tables, err = s.materialsTables(ctx, f, houses)
	case "finance":
		rep.Title = "Финансовый отчёт"
		rep.Tables, err = s.financeTables(ctx, f, houses)
	case "timesheet":
		rep.Title = "Табель учёта рабочего времени"
		rep.Tables, err = s.timesheetTables(ctx, f, houses, complexes)
	case "stock":
		rep.Title = "Отчёт по складу"
		rep.Tables, err = s.stockTables(ctx, f)
	default:
		return rep, ErrNotFound
	}
	return rep, err
}

// texts of codes, as SQL expressions
const (
	premiseSQL  = `CASE p.kind WHEN 'apartment' THEN 'кв. ' WHEN 'parking' THEN 'м/м ' WHEN 'storage' THEN 'кладовка ' ELSE 'пом. ' END || p.number`
	statusSQL   = `CASE r.status WHEN 'new' THEN 'Новая' WHEN 'assigned' THEN 'Назначена' WHEN 'in_progress' THEN 'В работе' WHEN 'paused' THEN 'Приостановлена' WHEN 'resident_review' THEN 'Ждёт приёмки' WHEN 'returned' THEN 'Возвращена' WHEN 'closed' THEN 'Закрыта' WHEN 'cancelled' THEN 'Отменена' ELSE r.status END`
	prioritySQL = `CASE r.priority WHEN 'emergency' THEN 'Аварийная' WHEN 'urgent' THEN 'Срочная' WHEN 'planned' THEN 'Плановая' ELSE 'Обычная' END`
	sourceSQL   = `CASE r.source WHEN 'telegram' THEN 'Telegram' WHEN 'phone' THEN 'Звонок' ELSE 'Внутренняя' END`
	methodSQL   = `CASE r.payment_method WHEN 'cash' THEN 'Наличные' WHEN 'click' THEN 'Click' WHEN 'payme' THEN 'Payme' WHEN 'uzum' THEN 'Uzum' WHEN 'transfer' THEN 'Перечисление' ELSE COALESCE(r.payment_method, '') END`
	materialSQL = `concat_ws(', ', m.name_ru, NULLIF(m.brand, ''), 'арт. ' || NULLIF(m.article, ''))`
	// written off to the request, at the price of the operation
	usedSumSQL  = `(SELECT COALESCE(round(sum(mv.qty * mv.price)), 0) FROM stock_moves mv WHERE mv.request_id = r.id AND mv.kind = 'writeoff')::bigint`
	usedListSQL = `(SELECT string_agg(` + materialSQL + ` || ' — ' || trim_scale(x.qty) || ' ' || m.unit, '; ' ORDER BY m.name_ru)
		FROM (SELECT mv.material_id, sum(mv.qty) AS qty FROM stock_moves mv WHERE mv.request_id = r.id AND mv.kind = 'writeoff' GROUP BY 1) x JOIN materials m ON m.id = x.material_id)`
	// hours from the start of work to the report, without pauses
	workHoursSQL = `(SELECT round((extract(epoch FROM sum(w.until - w.since)) / 3600)::numeric, 2)::float8 FROM request_work w WHERE w.request_id = r.id)`
)

func (s *Service) requestsTables(ctx context.Context, f TableFilter, houses []int64) ([]Table, error) {
	args := []any{f.From, f.To, houses, f.StaffID}
	const where = ` WHERE r.created_at >= $1 AND r.created_at < $2 AND ($3::bigint[] IS NULL OR p.house_id = ANY($3)) AND ($4 = 0 OR r.assignee_id = $4)`
	list, err := s.queryTable(ctx, "Заявки", "request", []tcol{
		{"id", "№", office.Int, false}, {"created", "Создана", office.DateTime, false}, {"complex", "ЖК", office.Text, false}, {"house", "Дом", office.Text, false},
		{"premise", "Помещение", office.Text, false}, {"resident", "Житель", office.Text, false}, {"phone", "Телефон", office.Text, false},
		{"category", "Категория", office.Text, false}, {"text", "Описание", office.Text, false}, {"source", "Источник", office.Text, false},
		{"priority", "Приоритет", office.Text, false}, {"status", "Статус", office.Text, false}, {"worker", "Исполнитель", office.Text, false},
		{"react", "Реакция, мин", office.Int, false}, {"closed", "Закрыта", office.DateTime, false}, {"late", "Срок", office.Text, false},
		{"rating", "Оценка", office.Int, false}, {"returns", "Возвратов", office.Int, true}, {"sum", "Сумма, сум", office.Sum, true}, {"payment", "Оплата", office.Text, false},
	}, `SELECT r.id, r.id, r.created_at, cx.name, h.name, `+premiseSQL+`,
		COALESCE((SELECT string_agg(o.full_name, ', ') FROM premise_owners po JOIN owners o ON o.id = po.owner_id WHERE po.premise_id = p.id), u.first_name),
		'+' || COALESCE(u.phone, r.contact_phone), COALESCE(r.category_ru, 'Без категории'), r.description, `+sourceSQL+`, `+prioritySQL+`, `+statusSQL+`, st.full_name,
		round(extract(epoch FROM r.reacted_at - r.created_at) / 60)::bigint, CASE WHEN r.status = 'closed' THEN r.closed_at END,
		CASE WHEN r.status = 'cancelled' THEN '' WHEN COALESCE(r.closed_at, now()) > r.resolve_deadline THEN 'нарушен' WHEN r.status = 'closed' THEN 'в срок' ELSE 'идёт' END,
		r.rating, r.reopen_count, CASE WHEN r.paid THEN r.final_price END,
		CASE r.payment_status WHEN 'paid' THEN 'оплачена' WHEN 'pending' THEN 'ждёт оплаты' ELSE '' END
	FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id JOIN complexes cx ON cx.id = h.complex_id
	LEFT JOIN tg_users u ON u.id = r.tg_user_id LEFT JOIN staff st ON st.id = r.assignee_id`+where+` ORDER BY r.created_at`, args...)
	if err != nil {
		return nil, err
	}
	group := func(title, column, expr string) (Table, error) {
		return s.queryTable(ctx, title, "", []tcol{{"name", column, office.Text, false}, {"n", "Принято", office.Int, true}, {"closed", "Выполнено", office.Int, true},
			{"cancelled", "Отменено", office.Int, true}, {"open", "Открыто", office.Int, true}, {"late", "Срок нарушен", office.Int, true},
			{"hours", "Среднее время, ч", office.Qty, false}, {"rating", "Средняя оценка", office.Qty, false}},
			`SELECT `+expr+`, count(*), count(*) FILTER (WHERE r.status = 'closed'), count(*) FILTER (WHERE r.status = 'cancelled'),
			count(*) FILTER (WHERE r.status NOT IN ('closed','cancelled')),
			count(*) FILTER (WHERE r.status <> 'cancelled' AND COALESCE(r.closed_at, now()) > r.resolve_deadline),
			round((avg(extract(epoch FROM r.closed_at - r.created_at)) FILTER (WHERE r.status = 'closed') / 3600)::numeric, 1)::float8, round(avg(r.rating), 2)::float8
			FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id LEFT JOIN staff st ON st.id = r.assignee_id`+where+`
			GROUP BY 1 ORDER BY 2 DESC, 1`, args...)
	}
	byCategory, err := group("По категориям", "Категория", `COALESCE(r.category_ru, 'Без категории')`)
	if err != nil {
		return nil, err
	}
	byHouse, err := group("По домам", "Дом", `h.name`)
	return []Table{list, byCategory, byHouse}, err
}

func (s *Service) worksTables(ctx context.Context, f TableFilter, houses []int64) ([]Table, error) {
	args := []any{f.From, f.To, houses, f.StaffID}
	const from = ` FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id LEFT JOIN staff st ON st.id = r.assignee_id
		LEFT JOIN services sv ON sv.id = r.service_id LEFT JOIN request_acts a ON a.request_id = r.id AND a.kind = 'completion'
		WHERE r.status = 'closed' AND r.closed_at >= $1 AND r.closed_at < $2 AND ($3::bigint[] IS NULL OR p.house_id = ANY($3)) AND ($4 = 0 OR r.assignee_id = $4)`
	list, err := s.queryTable(ctx, "Выполненные работы", "request", []tcol{
		{"act", "№ акта", office.Text, false}, {"id", "№ заявки", office.Int, false}, {"closed", "Закрыта", office.DateTime, false}, {"house", "Дом", office.Text, false},
		{"premise", "Помещение", office.Text, false}, {"work", "Работа", office.Text, false}, {"done", "Что сделано", office.Text, false}, {"worker", "Исполнитель", office.Text, false},
		{"hours", "Время работы, ч", office.Qty, true}, {"materials", "Материалы", office.Text, false}, {"materialsSum", "Материалы, сум", office.Sum, true},
		{"sum", "Платная услуга, сум", office.Sum, true}, {"rating", "Оценка", office.Int, false},
	}, `SELECT r.id, a.number, r.id, r.closed_at, h.name, `+premiseSQL+`, COALESCE(sv.title_ru, r.category_ru, 'Без категории'),
		COALESCE(a.works, (SELECT e.comment FROM request_events e WHERE e.request_id = r.id AND e.action = 'report' ORDER BY e.id DESC LIMIT 1)), st.full_name,
		`+workHoursSQL+`, `+usedListSQL+`, `+usedSumSQL+`, CASE WHEN r.paid THEN r.final_price END, r.rating`+from+` ORDER BY r.closed_at`, args...)
	if err != nil {
		return nil, err
	}
	group := func(title, column, expr string) (Table, error) {
		return s.queryTable(ctx, title, "", []tcol{{"name", column, office.Text, false}, {"n", "Работ", office.Int, true}, {"hours", "Время работы, ч", office.Qty, true},
			{"materials", "Материалы, сум", office.Sum, true}, {"sum", "Платные услуги, сум", office.Sum, true}, {"rating", "Средняя оценка", office.Qty, false}},
			`SELECT `+expr+`, count(*), COALESCE(round(sum(`+workHoursSQL+`)::numeric, 1), 0)::float8, COALESCE(sum(`+usedSumSQL+`), 0)::bigint,
			COALESCE(sum(r.final_price) FILTER (WHERE r.paid), 0)::bigint, round(avg(r.rating), 2)::float8`+from+` GROUP BY 1 ORDER BY 2 DESC, 1`, args...)
	}
	byWorker, err := group("По исполнителям", "Исполнитель", `COALESCE(st.full_name, 'Без исполнителя')`)
	if err != nil {
		return nil, err
	}
	byWork, err := group("По видам работ", "Работа", `COALESCE(sv.title_ru, r.category_ru, 'Без категории')`)
	return []Table{list, byWorker, byWork}, err
}

// materialsTables: consumables written off in the period. A write-off of a warehouse has no house, so it is shown
// only when the report is not limited to a house or a complex.
func (s *Service) materialsTables(ctx context.Context, f TableFilter, houses []int64) ([]Table, error) {
	args := []any{f.From, f.To, houses, f.StaffID}
	const from = ` FROM stock_moves mv JOIN materials m ON m.id = mv.material_id LEFT JOIN requests r ON r.id = mv.request_id
		LEFT JOIN premises p ON p.id = r.premise_id LEFT JOIN houses h ON h.id = p.house_id LEFT JOIN staff st ON st.id = mv.holder_id
		LEFT JOIN stock_docs d ON d.id = mv.doc_id
		WHERE mv.kind = 'writeoff' AND mv.created_at >= $1 AND mv.created_at < $2 AND ($3::bigint[] IS NULL OR p.house_id = ANY($3)) AND ($4 = 0 OR mv.holder_id = $4)`
	total, err := s.queryTable(ctx, "Расходники за период", "", []tcol{
		{"name", "Наименование", office.Text, false}, {"brand", "Фирма", office.Text, false}, {"article", "Артикул", office.Text, false}, {"unit", "Ед.", office.Text, false},
		{"qty", "Количество", office.Qty, false}, {"price", "Средняя цена, сум", office.Sum, false}, {"sum", "Сумма, сум", office.Sum, true}, {"requests", "Заявок", office.Int, false},
		{"other", "Списано без заявки", office.Qty, false}, {"left", "Остаток сейчас", office.Qty, false},
	}, `SELECT m.name_ru, m.brand, m.article, m.unit, sum(mv.qty)::float8, round(sum(mv.qty * mv.price) / NULLIF(sum(mv.qty) FILTER (WHERE mv.price IS NOT NULL), 0))::bigint,
		COALESCE(round(sum(mv.qty * mv.price)), 0)::bigint, count(DISTINCT mv.request_id), COALESCE(sum(mv.qty) FILTER (WHERE mv.request_id IS NULL), 0)::float8,
		COALESCE((SELECT sum(x.qty) FROM stock x WHERE x.material_id = m.id), 0)::float8`+from+`
		GROUP BY m.id ORDER BY 7 DESC, 1, 2`, args...)
	if err != nil {
		return nil, err
	}
	list, err := s.queryTable(ctx, "Списания", "request", []tcol{
		{"at", "Дата", office.DateTime, false}, {"name", "Наименование", office.Text, false}, {"brand", "Фирма", office.Text, false}, {"article", "Артикул", office.Text, false},
		{"unit", "Ед.", office.Text, false}, {"qty", "Количество", office.Qty, false}, {"price", "Цена, сум", office.Sum, false}, {"sum", "Сумма, сум", office.Sum, true},
		{"request", "№ заявки", office.Int, false}, {"house", "Дом", office.Text, false}, {"premise", "Помещение", office.Text, false}, {"worker", "Исполнитель", office.Text, false},
		{"comment", "Причина", office.Text, false}, {"doc", "Документ", office.Text, false},
	}, `SELECT COALESCE(mv.request_id, 0), mv.created_at, m.name_ru, m.brand, m.article, m.unit, mv.qty::float8, mv.price, COALESCE(round(mv.qty * mv.price), 0)::bigint, mv.request_id,
		h.name, `+premiseSQL+`, st.full_name, COALESCE(mv.comment, r.category_ru), d.number`+from+` ORDER BY mv.created_at, mv.id`, args...)
	if err != nil {
		return nil, err
	}
	group := func(title, column, expr string) (Table, error) {
		return s.queryTable(ctx, title, "", []tcol{{"name", column, office.Text, false}, {"items", "Наименований", office.Int, false}, {"requests", "Заявок", office.Int, false}, {"sum", "Сумма, сум", office.Sum, true}},
			`SELECT `+expr+`, count(DISTINCT m.id), count(DISTINCT mv.request_id), COALESCE(round(sum(mv.qty * mv.price)), 0)::bigint`+from+` GROUP BY 1 ORDER BY 4 DESC, 1`, args...)
	}
	byWorker, err := group("По исполнителям", "Исполнитель", `COALESCE(st.full_name, 'Со склада')`)
	if err != nil {
		return nil, err
	}
	byHouse, err := group("По домам", "Дом", `COALESCE(h.name, 'Без заявки')`)
	return []Table{total, list, byWorker, byHouse}, err
}

func (s *Service) financeTables(ctx context.Context, f TableFilter, houses []int64) ([]Table, error) {
	args := []any{f.From, f.To, houses}
	const inHouses = `($3::bigint[] IS NULL OR p.house_id = ANY($3))`
	const billed = `r.paid AND r.status = 'closed' AND r.closed_at >= $1 AND r.closed_at < $2`
	const paid = `r.payment_status = 'paid' AND r.paid_at >= $1 AND r.paid_at < $2`
	// purchases and write-offs without a request belong to the whole company: not shown for one house
	summary, err := s.queryTable(ctx, "Итоги", "", []tcol{{"name", "Показатель", office.Text, false}, {"n", "Количество", office.Int, false}, {"sum", "Сумма, сум", office.Sum, false}}, `
		WITH q AS (SELECT r.*, `+usedSumSQL+` AS used FROM requests r JOIN premises p ON p.id = r.premise_id WHERE `+inHouses+`),
		mv AS (SELECT x.*, round(x.qty * x.price)::bigint AS total FROM stock_moves x LEFT JOIN requests r ON r.id = x.request_id LEFT JOIN premises p ON p.id = r.premise_id
		       WHERE x.created_at >= $1 AND x.created_at < $2 AND (($3::bigint[] IS NULL) OR p.house_id = ANY($3)))
		SELECT name, qty, total FROM (VALUES
			(1, 'Начислено за платные услуги', (SELECT count(*) FROM q r WHERE `+billed+`), (SELECT COALESCE(sum(final_price), 0)::bigint FROM q r WHERE `+billed+`)),
			(2, 'Получено оплат', (SELECT count(*) FROM q r WHERE `+paid+`), (SELECT COALESCE(sum(final_price), 0)::bigint FROM q r WHERE `+paid+`)),
			(3, 'Не оплачено на сегодня (за всё время)', (SELECT count(*) FROM q r WHERE r.payment_status = 'pending'), (SELECT COALESCE(sum(final_price), 0)::bigint FROM q r WHERE r.payment_status = 'pending')),
			(4, 'Материалы на заявки', (SELECT count(DISTINCT request_id) FROM mv WHERE kind = 'writeoff' AND request_id IS NOT NULL), (SELECT COALESCE(sum(total), 0)::bigint FROM mv WHERE kind = 'writeoff' AND request_id IS NOT NULL)),
			(5, 'в том числе на платные заявки', (SELECT count(DISTINCT mv.request_id) FROM mv JOIN q ON q.id = mv.request_id WHERE mv.kind = 'writeoff' AND q.paid),
			    (SELECT COALESCE(sum(mv.total), 0)::bigint FROM mv JOIN q ON q.id = mv.request_id WHERE mv.kind = 'writeoff' AND q.paid)),
			(6, 'Списано без заявки', (SELECT count(*) FROM mv WHERE kind = 'writeoff' AND request_id IS NULL), (SELECT COALESCE(sum(total), 0)::bigint FROM mv WHERE kind = 'writeoff' AND request_id IS NULL)),
			(7, 'Закуплено материалов (приход)', (SELECT count(*) FROM mv WHERE kind = 'receipt'), (SELECT COALESCE(sum(total), 0)::bigint FROM mv WHERE kind = 'receipt'))
		) AS t(n, name, qty, total) WHERE $3::bigint[] IS NULL OR n < 6 ORDER BY n`, args...)
	if err != nil {
		return nil, err
	}
	list, err := s.queryTable(ctx, "Платные заявки", "request", []tcol{
		{"id", "№ заявки", office.Int, false}, {"closed", "Закрыта", office.DateTime, false}, {"house", "Дом", office.Text, false}, {"premise", "Помещение", office.Text, false},
		{"account", "Лицевой счёт", office.Text, false}, {"cadastre", "Кадастровый номер", office.Text, false}, {"service", "Услуга", office.Text, false}, {"worker", "Исполнитель", office.Text, false},
		{"sum", "Начислено, сум", office.Sum, true}, {"paid", "Оплачено, сум", office.Sum, true}, {"debt", "Долг, сум", office.Sum, true}, {"method", "Способ", office.Text, false},
		{"paidAt", "Дата оплаты", office.DateTime, false}, {"materials", "Материалы, сум", office.Sum, true},
	}, `SELECT r.id, r.id, r.closed_at, h.name, `+premiseSQL+`,
		(SELECT a.value FROM account_ids a WHERE a.premise_id = p.id AND a.kind = 'uk' ORDER BY a.id LIMIT 1),
		(SELECT a.value FROM account_ids a WHERE a.premise_id = p.id AND a.kind = 'cadastre' ORDER BY length(a.value_norm), a.id LIMIT 1),
		COALESCE(sv.title_ru, r.category_ru), st.full_name, r.final_price, CASE WHEN r.payment_status = 'paid' THEN r.final_price ELSE 0 END,
		CASE WHEN r.payment_status = 'pending' THEN r.final_price ELSE 0 END, `+methodSQL+`, r.paid_at, `+usedSumSQL+`
		FROM requests r JOIN premises p ON p.id = r.premise_id JOIN houses h ON h.id = p.house_id LEFT JOIN services sv ON sv.id = r.service_id LEFT JOIN staff st ON st.id = r.assignee_id
		WHERE `+inHouses+` AND ((`+billed+`) OR (`+paid+`)) ORDER BY r.closed_at`, args...)
	if err != nil {
		return nil, err
	}
	methods, err := s.queryTable(ctx, "По способам оплаты", "", []tcol{{"name", "Способ", office.Text, false}, {"n", "Оплат", office.Int, true}, {"sum", "Сумма, сум", office.Sum, true}},
		`SELECT `+methodSQL+`, count(*), COALESCE(sum(r.final_price), 0)::bigint FROM requests r JOIN premises p ON p.id = r.premise_id
		WHERE `+inHouses+` AND `+paid+` GROUP BY 1 ORDER BY 3 DESC`, args...)
	if err != nil {
		return nil, err
	}
	byHouse, err := s.queryTable(ctx, "По домам", "", []tcol{{"house", "Дом", office.Text, false}, {"billed", "Начислено, сум", office.Sum, true}, {"paid", "Оплачено, сум", office.Sum, true},
		{"debt", "Долг на сегодня, сум", office.Sum, true}, {"materials", "Материалы на заявки, сум", office.Sum, true}},
		`SELECT h.name, COALESCE(sum(r.final_price) FILTER (WHERE `+billed+`), 0)::bigint, COALESCE(sum(r.final_price) FILTER (WHERE `+paid+`), 0)::bigint,
			COALESCE(sum(r.final_price) FILTER (WHERE r.payment_status = 'pending'), 0)::bigint,
			(SELECT COALESCE(round(sum(mv.qty * mv.price)), 0)::bigint FROM stock_moves mv JOIN requests q ON q.id = mv.request_id JOIN premises qp ON qp.id = q.premise_id
			 WHERE qp.house_id = h.id AND mv.kind = 'writeoff' AND mv.created_at >= $1 AND mv.created_at < $2)
		FROM houses h JOIN premises p ON p.house_id = h.id LEFT JOIN requests r ON r.premise_id = p.id WHERE `+inHouses+` GROUP BY h.id ORDER BY h.name`, args...)
	if err != nil {
		return nil, err
	}
	out := []Table{summary, list, methods, byHouse}
	if houses == nil {
		buys, err := s.queryTable(ctx, "Закупки", "", []tcol{{"at", "Дата", office.DateTime, false}, {"doc", "Документ", office.Text, false}, {"from", "Поставщик", office.Text, false},
			{"name", "Наименование", office.Text, false}, {"qty", "Количество", office.Qty, false}, {"unit", "Ед.", office.Text, false}, {"price", "Цена, сум", office.Sum, false}, {"sum", "Сумма, сум", office.Sum, true}},
			`SELECT mv.created_at, d.number, COALESCE(d.counterparty, mv.comment), `+materialSQL+`, mv.qty::float8, m.unit, mv.price, COALESCE(round(mv.qty * mv.price), 0)::bigint
			FROM stock_moves mv JOIN materials m ON m.id = mv.material_id LEFT JOIN stock_docs d ON d.id = mv.doc_id
			WHERE mv.kind = 'receipt' AND mv.created_at >= $1 AND mv.created_at < $2 ORDER BY mv.created_at, mv.id`, f.From, f.To)
		if err != nil {
			return nil, err
		}
		out = append(out, buys)
	}
	return out, nil
}

// stockTables: the turnover of the warehouses for a period and the list of operations behind it.
func (s *Service) stockTables(ctx context.Context, f TableFilter) ([]Table, error) {
	hands := f.Warehouse == "hands"
	var cx *int64
	if f.Warehouse != "" && !hands {
		var id int64
		if _, err := fmt.Sscan(f.Warehouse, &id); err != nil || id < 0 {
			return nil, invalid("Склад не найден")
		}
		if err := s.warehouseAllowed(ctx, f.Scope, id); err != nil {
			return nil, err
		}
		cx = &id
	}
	cols := []tcol{{"place", "Склад", office.Text, false}, {"name", "Наименование", office.Text, false}, {"brand", "Фирма", office.Text, false}, {"article", "Артикул", office.Text, false}, {"unit", "Ед.", office.Text, false},
		{"opening", "Остаток на начало", office.Qty, false}, {"receipt", "Приход", office.Qty, false}, {"moved_in", "Перемещено сюда", office.Qty, false}, {"returned", "Возврат от мастеров", office.Qty, false},
		{"issued", "Выдано мастерам", office.Qty, false}, {"moved_out", "Перемещено отсюда", office.Qty, false}, {"written", "Списано", office.Qty, false}, {"regrade", "Пересорт ±", office.Qty, false},
		{"adjust", "Инвентаризация ±", office.Qty, false}, {"closing", "Остаток на конец", office.Qty, false}, {"price", "Цена, сум", office.Sum, false},
		{"openingSum", "На начало, сум", office.Sum, true}, {"closingSum", "На конец, сум", office.Sum, true}}
	if hands {
		cols[0].title, cols[8].title, cols[9].title = "Исполнитель", "Получено со склада", "Возвращено на склад"
	}
	turnover, err := s.queryTable(ctx, "Обороты по складу", "", cols, `
		WITH eff AS (
			SELECT material_id, COALESCE(holder_id, 0) AS holder, COALESCE(complex_id, 0) AS cx, sum(delta) AS since, COALESCE(sum(delta) FILTER (WHERE created_at >= $2), 0) AS after,
			       COALESCE(sum(delta) FILTER (WHERE created_at < $2 AND kind = 'receipt'), 0) AS receipt,
			       COALESCE(sum(delta) FILTER (WHERE created_at < $2 AND kind = 'transfer' AND delta > 0), 0) AS moved_in,
			       COALESCE(sum(-delta) FILTER (WHERE created_at < $2 AND kind = 'transfer' AND delta < 0), 0) AS moved_out,
			       COALESCE(sum(delta) FILTER (WHERE created_at < $2 AND kind IN ('issue', 'return') AND delta > 0), 0) AS taken,
			       COALESCE(sum(-delta) FILTER (WHERE created_at < $2 AND kind IN ('issue', 'return') AND delta < 0), 0) AS given,
			       COALESCE(sum(-delta) FILTER (WHERE created_at < $2 AND kind = 'writeoff'), 0) AS written,
			       COALESCE(sum(delta) FILTER (WHERE created_at < $2 AND kind = 'regrade'), 0) AS regrade,
			       COALESCE(sum(delta) FILTER (WHERE created_at < $2 AND kind = 'adjust'), 0) AS adjust
			FROM stock_effects WHERE created_at >= $1 GROUP BY 1, 2, 3),
		bal AS (SELECT material_id, COALESCE(holder_id, 0) AS holder, COALESCE(complex_id, 0) AS cx, qty FROM stock),
		t AS (
			SELECT material_id, holder, cx, COALESCE(b.qty, 0) - COALESCE(e.since, 0) AS opening, COALESCE(b.qty, 0) - COALESCE(e.after, 0) AS closing,
			       e.receipt, e.moved_in, e.moved_out, e.taken, e.given, e.written, e.regrade, e.adjust
			FROM bal b FULL JOIN eff e USING (material_id, holder, cx))
		SELECT COALESCE(st.full_name, 'ЖК ' || c.name, 'Общий склад'), m.name_ru, m.brand, m.article, m.unit, t.opening::float8, COALESCE(t.receipt, 0)::float8, COALESCE(t.moved_in, 0)::float8,
		       COALESCE(t.taken, 0)::float8, COALESCE(t.given, 0)::float8, COALESCE(t.moved_out, 0)::float8, COALESCE(t.written, 0)::float8, COALESCE(t.regrade, 0)::float8, COALESCE(t.adjust, 0)::float8,
		       t.closing::float8, COALESCE(m.cost, m.price), round(t.opening * COALESCE(m.cost, m.price, 0))::bigint, round(t.closing * COALESCE(m.cost, m.price, 0))::bigint
		FROM t JOIN materials m ON m.id = t.material_id LEFT JOIN staff st ON st.id = t.holder LEFT JOIN complexes c ON c.id = t.cx
		WHERE (t.holder > 0) = $3 AND ($4::bigint IS NULL OR t.cx = $4) AND ($5 = 0 OR t.holder = $5)
		  AND ($6::bigint[] IS NULL OR (t.holder = 0 AND (t.cx = 0 OR t.cx = ANY($6))) OR (t.holder > 0 AND `+workerInScope("t.holder", "$6")+`))
		  AND (t.opening <> 0 OR t.closing <> 0 OR t.receipt + t.moved_in + t.moved_out + t.taken + t.given + t.written + abs(t.regrade) + abs(t.adjust) > 0)
		ORDER BY t.holder > 0, t.cx, 1, m.name_ru, m.brand`, f.From, f.To, hands, cx, f.StaffID, f.Scope.param())
	if err != nil {
		return nil, err
	}
	turnover.Note = "Остаток в деньгах — по последней закупочной цене (если её нет — по цене продажи)."
	moves, err := s.queryTable(ctx, "Операции", "doc", []tcol{{"at", "Дата", office.DateTime, false}, {"kind", "Операция", office.Text, false}, {"doc", "Накладная", office.Text, false},
		{"name", "Наименование", office.Text, false}, {"brand", "Фирма", office.Text, false}, {"article", "Артикул", office.Text, false}, {"qty", "Количество", office.Qty, false}, {"unit", "Ед.", office.Text, false}, {"price", "Цена, сум", office.Sum, false},
		{"sum", "Сумма, сум", office.Sum, false}, {"from", "Откуда", office.Text, false}, {"to", "Куда", office.Text, false}, {"comment", "Комментарий", office.Text, false}, {"by", "Кто провёл", office.Text, false}},
		`WITH w AS (SELECT mv.*, COALESCE('ЖК ' || c.name, 'Общий склад') AS wh, COALESCE('ЖК ' || tc.name, 'Общий склад') AS twh, st.full_name AS person
			FROM stock_moves mv LEFT JOIN complexes c ON c.id = mv.complex_id LEFT JOIN complexes tc ON tc.id = mv.to_complex_id LEFT JOIN staff st ON st.id = mv.holder_id)
		SELECT COALESCE(w.doc_id, 0), w.created_at, CASE w.kind WHEN 'receipt' THEN 'Приход' WHEN 'issue' THEN 'Выдача мастеру' WHEN 'return' THEN 'Возврат' WHEN 'transfer' THEN 'Перемещение' WHEN 'writeoff' THEN 'Списание' WHEN 'regrade' THEN 'Пересорт' ELSE 'Инвентаризация' END,
		       d.number, m.name_ru, m.brand, m.article, w.qty::float8, m.unit, w.price, round(w.qty * w.price)::bigint,
		       CASE w.kind WHEN 'receipt' THEN d.counterparty WHEN 'return' THEN w.person WHEN 'issue' THEN w.wh WHEN 'transfer' THEN w.wh ELSE COALESCE(w.person, w.wh) END,
		       CASE w.kind WHEN 'receipt' THEN w.wh WHEN 'return' THEN w.wh WHEN 'issue' THEN w.person WHEN 'transfer' THEN w.twh WHEN 'writeoff' THEN 'Заявка №' || w.request_id END,
		       w.comment, a.full_name
		FROM w JOIN materials m ON m.id = w.material_id LEFT JOIN stock_docs d ON d.id = w.doc_id LEFT JOIN staff a ON a.id = w.actor_id
		WHERE w.created_at >= $1 AND w.created_at < $2
		  AND (CASE WHEN $3 THEN w.holder_id IS NOT NULL AND ($5 = 0 OR w.holder_id = $5)
		            ELSE NOT (w.holder_id IS NOT NULL AND w.kind IN ('writeoff', 'adjust', 'regrade'))
		                 AND ($4::bigint IS NULL OR COALESCE(w.complex_id, 0) = $4 OR (w.kind = 'transfer' AND COALESCE(w.to_complex_id, 0) = $4)) END)
		  AND ($6::bigint[] IS NULL OR ((w.complex_id IS NULL OR w.complex_id = ANY($6) OR w.to_complex_id = ANY($6)) AND (w.holder_id IS NULL OR w.complex_id IS NOT NULL OR `+workerInScope("w.holder_id", "$6")+`)))
		ORDER BY w.created_at, w.id`, f.From, f.To, hands, cx, f.StaffID, f.Scope.param())
	return []Table{turnover, moves}, err
}

// ---------- Subscribers ----------

type SubscriberFilter struct {
	Query                 string
	ComplexID, HouseID    int64
	Entrance, Number      string
	Kind                  string
	FloorFrom, FloorTo    *int
	AreaFrom, AreaTo      *float64
	Role                  string // owner | family | tenant | none (no owner in the registry)
	Language              string
	InBot, Verified       *bool
	Blocked               *bool
	Consent               *bool
	HasCadastre, HasPhone *bool
	HasOpen, HasDebt      *bool
	RegisteredFrom        *time.Time // in the bot
	RegisteredTo          *time.Time // exclusive
	RequestsFrom          int
	Scope                 Scope
	Sort                  string // address | name | registered | requests
	Limit, Offset         int
}

var subscriberSort = map[string]string{
	"": "h.name, p.kind, length(p.number), p.number, who.role", "address": "h.name, p.kind, length(p.number), p.number, who.role",
	"name": "lower(COALESCE(o.full_name, u.first_name)) NULLS LAST, p.id", "registered": "u.created_at DESC NULLS LAST, p.id", "requests": "rq.total DESC, p.id",
}

// Subscribers lists the people of the registry and of the bot: one row per person and premise,
// and premises without a known owner.
func (s *Service) Subscribers(ctx context.Context, f SubscriberFilter) (Table, int, error) {
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{"true"}
	and := func(cond string) { where = append(where, cond) }
	if !f.Scope.All() {
		and("h.complex_id = ANY(" + arg(f.Scope.Complexes) + ")")
	}
	if f.ComplexID > 0 {
		and("h.complex_id = " + arg(f.ComplexID))
	}
	if f.HouseID > 0 {
		and("h.id = " + arg(f.HouseID))
	}
	if f.Entrance != "" {
		and("p.entrance = " + arg(f.Entrance))
	}
	if f.Number != "" {
		and("lower(p.number) = lower(" + arg(f.Number) + ")")
	}
	if f.Kind != "" {
		and("p.kind = " + arg(f.Kind))
	}
	if f.FloorFrom != nil {
		and("p.floor >= " + arg(*f.FloorFrom))
	}
	if f.FloorTo != nil {
		and("p.floor <= " + arg(*f.FloorTo))
	}
	if f.AreaFrom != nil {
		and("p.area >= " + arg(*f.AreaFrom))
	}
	if f.AreaTo != nil {
		and("p.area <= " + arg(*f.AreaTo))
	}
	if f.Role != "" {
		and("who.role = " + arg(f.Role))
	}
	if f.Language != "" {
		and("COALESCE(u.language, o.language) = " + arg(f.Language))
	}
	yes := func(v *bool, cond string) {
		if v != nil && *v {
			and("(" + cond + ")")
		} else if v != nil {
			and("NOT COALESCE((" + cond + "), false)")
		}
	}
	yes(f.InBot, "u.id IS NOT NULL")
	yes(f.Verified, "who.verified")
	yes(f.Blocked, "u.blocked")
	yes(f.Consent, "consent.version IS NOT NULL")
	yes(f.HasCadastre, "EXISTS (SELECT 1 FROM account_ids a WHERE a.premise_id = p.id AND a.kind = 'cadastre')")
	yes(f.HasPhone, "COALESCE(u.phone, o.phone) IS NOT NULL")
	yes(f.HasOpen, "rq.open > 0")
	yes(f.HasDebt, "rq.debt > 0")
	if f.RegisteredFrom != nil {
		and("u.created_at >= " + arg(*f.RegisteredFrom))
	}
	if f.RegisteredTo != nil {
		and("u.created_at < " + arg(*f.RegisteredTo))
	}
	if f.RequestsFrom > 0 {
		and("rq.total >= " + arg(f.RequestsFrom))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		text := arg(q)
		cond := `o.full_name ILIKE '%' || ` + text + ` || '%' OR u.first_name ILIKE '%' || ` + text + ` || '%' OR u.username ILIKE '%' || ltrim(` + text + `, '@') || '%'`
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, q)
		if len(digits) >= 4 { // part of a phone, a cadastral number or a personal account
			d := arg(digits)
			cond += ` OR u.phone LIKE '%' || ` + d + ` || '%' OR o.phone LIKE '%' || ` + d + ` || '%' OR p.id IN (SELECT premise_id FROM account_ids WHERE value_norm LIKE '%' || ` + d + ` || '%')`
		}
		and("(" + cond + ")")
	}
	const from = `
		FROM (
			SELECT po.premise_id, po.owner_id, u.id AS tg_id, 'owner' AS role, rp.verified
			FROM premise_owners po LEFT JOIN (tg_users u JOIN resident_premises rp ON rp.tg_user_id = u.id) ON u.owner_id = po.owner_id AND rp.premise_id = po.premise_id
			UNION ALL
			SELECT rp.premise_id, NULL, u.id, rp.role, rp.verified FROM resident_premises rp JOIN tg_users u ON u.id = rp.tg_user_id
			WHERE NOT EXISTS (SELECT 1 FROM premise_owners po WHERE po.premise_id = rp.premise_id AND po.owner_id = u.owner_id)
			UNION ALL
			SELECT p.id, NULL, NULL, 'none', NULL FROM premises p
			WHERE NOT EXISTS (SELECT 1 FROM premise_owners po WHERE po.premise_id = p.id) AND NOT EXISTS (SELECT 1 FROM resident_premises rp WHERE rp.premise_id = p.id)
		) who
		JOIN premises p ON p.id = who.premise_id JOIN houses h ON h.id = p.house_id JOIN complexes cx ON cx.id = h.complex_id
		LEFT JOIN owners o ON o.id = who.owner_id LEFT JOIN tg_users u ON u.id = who.tg_id
		LEFT JOIN LATERAL (SELECT c.version, c.accepted_at FROM privacy_consents c WHERE c.tg_user_id = u.id AND c.revoked_at IS NULL ORDER BY c.version DESC LIMIT 1) consent ON true
		LEFT JOIN LATERAL (SELECT count(*) AS total, count(*) FILTER (WHERE r.status NOT IN ('closed','cancelled')) AS open, max(r.created_at) AS last,
			COALESCE(sum(r.final_price) FILTER (WHERE r.payment_status = 'pending'), 0) AS debt
			FROM requests r WHERE r.premise_id = p.id) rq ON true WHERE `
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+from+cond, args...).Scan(&total); err != nil {
		return Table{}, 0, err
	}
	order, ok := subscriberSort[f.Sort]
	if !ok {
		order = subscriberSort[""]
	}
	sql := `SELECT p.id, COALESCE(o.full_name, '') AS name, '+' || COALESCE(u.phone, o.phone),
		CASE who.role WHEN 'owner' THEN 'собственник' WHEN 'family' THEN 'член семьи' WHEN 'tenant' THEN 'арендатор' ELSE 'нет данных' END,
		h.name, p.entrance, p.floor, p.number, CASE p.kind WHEN 'apartment' THEN 'квартира' WHEN 'parking' THEN 'машиноместо' WHEN 'storage' THEN 'кладовка' ELSE 'нежилое' END, p.area::float8,
		(SELECT string_agg(a.value, ', ' ORDER BY length(a.value_norm)) FROM account_ids a WHERE a.premise_id = p.id AND a.kind = 'cadastre'),
		(SELECT string_agg(a.value, ', ' ORDER BY a.kind, a.id) FROM account_ids a WHERE a.premise_id = p.id AND a.kind <> 'cadastre'),
		cx.name, u.first_name, '@' || NULLIF(u.username, ''), CASE COALESCE(u.language, o.language) WHEN 'uz' THEN 'узбекский' WHEN 'ru' THEN 'русский' END,
		CASE WHEN u.id IS NULL THEN 'нет' WHEN u.blocked THEN 'заблокирован' WHEN who.verified THEN 'да' ELSE 'не подтверждён' END, u.created_at,
		CASE WHEN consent.version IS NOT NULL THEN 'версия ' || consent.version || ' от ' || to_char(consent.accepted_at AT TIME ZONE ` + arg(s.cfg.Location.String()) + `, 'DD.MM.YYYY') END,
		rq.total AS requests, rq.open, rq.last, rq.debt::bigint` + from + cond + ` ORDER BY ` + order
	if f.Limit > 0 {
		sql += fmt.Sprintf(" LIMIT %d OFFSET %d", f.Limit, max(f.Offset, 0))
	}
	t, err := s.queryTable(ctx, "Абоненты", "premise", []tcol{
		{"name", "ФИО (реестр)", office.Text, false}, {"phone", "Телефон", office.Text, false}, {"role", "Кто", office.Text, false}, {"house", "Дом", office.Text, false}, {"entrance", "Подъезд", office.Text, false},
		{"floor", "Этаж", office.Int, false}, {"number", "Помещение", office.Text, false}, {"kind", "Тип", office.Text, false}, {"area", "Площадь, м²", office.Qty, false},
		{"cadastre", "Кадастровый номер", office.Text, false}, {"accounts", "Лицевые счета", office.Text, false}, {"complex", "ЖК", office.Text, false},
		{"tgName", "Имя в Telegram", office.Text, false}, {"username", "Username", office.Text, false}, {"language", "Язык", office.Text, false}, {"inBot", "В боте", office.Text, false}, {"registered", "В боте с", office.Date, false},
		{"consent", "Согласие на обработку данных", office.Text, false}, {"requests", "Заявок", office.Int, false}, {"open", "Открыто", office.Int, false}, {"last", "Последняя заявка", office.Date, false},
		{"debt", "Долг за услуги, сум", office.Sum, false},
	}, sql, args...)
	return t, total, err
}
