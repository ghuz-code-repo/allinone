package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"allinone/backend/internal/service"
)

// ---------- dashboard and reports ----------

func (a *API) staffDashboard(w http.ResponseWriter, r *http.Request) {
	d, err := a.svc.Dashboard(r.Context(), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// reportFilter reads ?range=7|30|90|quarter|custom&from=YYYY-MM-DD&to=YYYY-MM-DD&houseId=N&complexId=N;
// a dispatcher's report covers only the complexes they serve.
func (a *API) reportFilter(r *http.Request) (service.ReportFilter, error) {
	loc := a.svc.Config().Location
	q := r.URL.Query()
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	f := service.ReportFilter{To: today.AddDate(0, 0, 1), Scope: scopeFrom(r.Context())}
	f.HouseID, _ = strconv.ParseInt(q.Get("houseId"), 10, 64)
	f.ComplexID, _ = strconv.ParseInt(q.Get("complexId"), 10, 64)
	switch q.Get("range") {
	case "7":
		f.From = today.AddDate(0, 0, -6)
	case "90":
		f.From = today.AddDate(0, 0, -89)
	case "quarter":
		m := (int(now.Month())-1)/3*3 + 1
		f.From = time.Date(now.Year(), time.Month(m), 1, 0, 0, 0, 0, loc)
	case "custom":
		from, err1 := time.ParseInLocation("2006-01-02", q.Get("from"), loc)
		to, err2 := time.ParseInLocation("2006-01-02", q.Get("to"), loc)
		if err1 != nil || err2 != nil || to.Before(from) {
			return f, service.ValidationError{Msg: "Укажите период: дата начала не позже даты конца"}
		}
		if to.Sub(from) > 366*24*time.Hour {
			return f, service.ValidationError{Msg: "Период — не больше года"}
		}
		f.From, f.To = from, to.AddDate(0, 0, 1)
	default:
		f.From = today.AddDate(0, 0, -29)
	}
	return f, nil
}

func (a *API) staffReport(w http.ResponseWriter, r *http.Request) {
	f, err := a.reportFilter(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	rep, err := a.svc.Report(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

var sourceRu = map[string]string{"telegram": "Telegram", "phone": "Звонок", "staff": "Внутренняя"}
var statusRu = map[string]string{
	"new": "Новая", "assigned": "Назначена", "in_progress": "В работе", "paused": "Приостановлена",
	"resident_review": "Ждёт приёмки", "returned": "Возвращена", "closed": "Закрыта", "cancelled": "Отменена",
}

func num(p *float64) string {
	if p == nil {
		return ""
	}
	return strings.Replace(strconv.FormatFloat(*p, 'f', 1, 64), ".", ",", 1)
}

func mins(p *float64) string {
	if p == nil {
		return ""
	}
	return strconv.Itoa(int(*p + 0.5))
}

// staffReportCSV exports the report as one CSV with blocks separated by an empty line (opens in Excel).
func (a *API) staffReportCSV(w http.ResponseWriter, r *http.Request) {
	f, err := a.reportFilter(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	rep, err := a.svc.Report(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	i := strconv.Itoa
	rows := [][]string{
		{"Период", rep.From + " — " + rep.To},
		{"Принято заявок", i(rep.Created)}, {"Выполнено", i(rep.Closed)}, {"Отменено", i(rep.Cancelled)},
		{"Реакция в срок, %", num(rep.ReactedInTime)}, {"Реакция, медиана, мин", mins(rep.ReactMedianMin)},
		{"Выполнено в срок, %", num(rep.DoneInTime)}, {"Выполнение, медиана, мин", mins(rep.DoneMedianMin)},
		{"Средняя оценка", num(rep.AvgRating)}, {"Оценок", i(rep.Ratings)}, {"Переоткрыто", i(rep.Reopened)},
		{"Аварий", i(rep.Emergencies)}, {"Аварии: до мастера на месте, медиана, мин", mins(rep.EmergencyArrive)},
		{"Просрочено сейчас", i(rep.OverdueNow)}, {"Открыто сейчас", i(rep.OpenNow)},
		{},
		{"Неделя с", "Принято", "Выполнено"},
	}
	for _, wk := range rep.Weeks {
		rows = append(rows, []string{wk.Week, i(wk.Created), i(wk.Closed)})
	}
	rows = append(rows, []string{}, []string{"Оценка", "Количество"})
	for n := 5; n >= 1; n-- {
		rows = append(rows, []string{strings.Repeat("★", n), i(rep.Stars[n-1])})
	}
	rows = append(rows, []string{}, []string{"Источник", "Заявок"})
	for _, x := range rep.Sources {
		rows = append(rows, []string{sourceRu[x.Name], i(x.Count)})
	}
	rows = append(rows, []string{}, []string{"Раздел", "Принято", "Выполнено", "Выполнение, медиана, мин", "В срок, %", "Оценка"})
	for _, x := range rep.Sections {
		rows = append(rows, []string{x.Name, i(x.Created), i(x.Closed), mins(x.DoneMedianMin), num(x.DoneInTime), num(x.AvgRating)})
	}
	rows = append(rows, []string{}, []string{"Мастер", "Назначено", "Принял", "Отказался", "Выполнено", "До прибытия, медиана, мин",
		"В срок, %", "Оценка", "Оценок", "Оценок 1–2", "Переоткрыто", "Сейчас в работе"})
	for _, x := range rep.Workers {
		rows = append(rows, []string{x.Name, i(x.Assigned), i(x.Accepted), i(x.Declined), i(x.Closed), mins(x.ArriveMedian),
			num(x.DoneInTime), num(x.AvgRating), i(x.Ratings), i(x.LowRatings), i(x.Reopened), i(x.OpenNow)})
	}
	rows = append(rows, []string{}, []string{"Дом", "Принято", "Выполнено", "Открыто", "Просрочено", "В срок, %", "Оценка"})
	for _, x := range rep.Houses {
		rows = append(rows, []string{x.Name, i(x.Created), i(x.Closed), i(x.OpenNow), i(x.OverdueNow), num(x.DoneInTime), num(x.AvgRating)})
	}
	writeCSV(w, fmt.Sprintf("report_%s_%s.csv", rep.From, rep.To), []string{"Отчёт по заявкам"}, rows)
}

// staffHouseWorksCSV: all works of a house completed in a quarter — for the owners' meeting or the HOA platform.
func (a *API) staffHouseWorksCSV(w http.ResponseWriter, r *http.Request) {
	loc := a.svc.Config().Location
	q := r.URL.Query()
	houseID, _ := strconv.ParseInt(q.Get("houseId"), 10, 64)
	year, _ := strconv.Atoi(q.Get("year"))
	quarter, _ := strconv.Atoi(q.Get("q"))
	if houseID <= 0 || year < 2020 || year > 2100 || quarter < 1 || quarter > 4 {
		fail(w, r, service.ValidationError{Msg: "Укажите дом, год и квартал"})
		return
	}
	if ok, err := a.svc.HouseInScope(r.Context(), scopeFrom(r.Context()), houseID); err != nil || !ok {
		if err == nil {
			err = service.ErrNotFound
		}
		fail(w, r, err)
		return
	}
	from := time.Date(year, time.Month((quarter-1)*3+1), 1, 0, 0, 0, 0, loc)
	house, list, err := a.svc.HouseWorks(r.Context(), houseID, from, from.AddDate(0, 3, 0))
	if err != nil {
		fail(w, r, err)
		return
	}
	rows := make([][]string, 0, len(list))
	for _, x := range list {
		rating, price := "", ""
		if x.Rating != nil {
			rating = strconv.Itoa(int(*x.Rating))
		}
		if x.Paid && x.FinalPrice != nil {
			price = strconv.FormatInt(*x.FinalPrice, 10)
		}
		inTime := "да"
		if x.ClosedAt.After(x.Deadline) {
			inTime = "нет"
		}
		rows = append(rows, []string{strconv.FormatInt(x.ID, 10), x.CreatedAt.In(loc).Format("02.01.2006"), x.ClosedAt.In(loc).Format("02.01.2006"),
			x.Premise, x.Work, x.Description, str(x.Worker), strconv.Itoa(x.PhotosAfter), inTime, rating, price})
	}
	name := fmt.Sprintf("works_%d_Q%d_%d.csv", year, quarter, houseID)
	writeCSV(w, name, []string{"№ заявки", "Создана", "Выполнена", "Помещение", "Работа", "Описание (" + house + ")", "Исполнитель",
		"Фото «после»", "В срок", "Оценка жителя", "Сумма платной услуги, сум"}, rows)
}

// ---------- settings ----------

func (a *API) adminSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.svc.Settings(r.Context()))
}

func (a *API) adminSettingsSave(w http.ResponseWriter, r *http.Request) {
	var st service.Settings
	if err := readJSON(r, &st); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SaveSettings(r.Context(), actorFrom(r.Context()), st); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.svc.Settings(r.Context()))
}

// ---------- reasons ----------

func (a *API) reasons(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Reasons(r.Context(), r.URL.Query().Get("kind"), r.URL.Query().Get("all") != "1")
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// residentReasons gives residents the low-rating reasons only.
func (a *API) residentReasons(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Reasons(r.Context(), "low_rating", true)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminReasonCreate(w http.ResponseWriter, r *http.Request) {
	var in service.ReasonInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateReason(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) adminReasonUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.ReasonInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdateReason(r.Context(), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- texts ----------

func (a *API) adminBotTexts(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.BotTexts(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) appTexts(w http.ResponseWriter, r *http.Request) {
	m, err := a.svc.AppTexts(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, m)
}

func (a *API) adminTextSave(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
		Uz  string `json:"uz"`
		Ru  string `json:"ru"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SaveText(r.Context(), actorFrom(r.Context()), body.Key, body.Uz, body.Ru); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- resident: low rating, ASAP, family and tenants ----------

func (a *API) residentFeedback(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Reasons []string `json:"reasons"`
		Comment string   `json:"comment"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	reopened, err := a.svc.LowRatingFeedback(r.Context(), claimsFrom(r.Context()).ID, id, body.Reasons, body.Comment)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"reopened": reopened})
}

func (a *API) residentAsap(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.ChooseAsap(r.Context(), claimsFrom(r.Context()).ID, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentMembers(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	list, err := a.svc.PremiseMembers(r.Context(), claimsFrom(r.Context()).ID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) residentInvite(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Role string `json:"role"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	inv, err := a.svc.CreateInvite(r.Context(), claimsFrom(r.Context()).ID, id, body.Role)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, inv)
}

func (a *API) residentRevokeMember(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	member, err := strconv.ParseInt(chi.URLParam(r, "member"), 10, 64)
	if err != nil {
		fail(w, r, service.ValidationError{Msg: "bad id"})
		return
	}
	if err := a.svc.RevokeMember(r.Context(), claimsFrom(r.Context()).ID, id, member); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentAcceptInvite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	address, err := a.svc.AcceptInviteResident(r.Context(), claimsFrom(r.Context()).ID, body.Code)
	if errors.Is(err, service.ErrInviteInvalid) {
		err = service.ValidationError{Msg: "invite_invalid"}
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"address": address})
}
