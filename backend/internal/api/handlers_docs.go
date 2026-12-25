package api

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/office"
	"allinone/backend/internal/service"
)

// ---------- files ----------

const (
	mimeXLSX = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	mimeDOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	mimeHTML = "text/html; charset=utf-8"
)

// writeFile sends a generated file; the name may contain Cyrillic letters.
func writeFile(w http.ResponseWriter, mime, name string, data []byte) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-store")
	if mime != mimeHTML {
		w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	}
	_, _ = w.Write(data)
}

// writeDoc sends a document as a printable page or, with the "docx" format, as a Word file.
func writeDoc(w http.ResponseWriter, r *http.Request, doc office.Doc, name, format string) {
	if format != "docx" {
		writeFile(w, mimeHTML, "", doc.HTML())
		return
	}
	data, err := doc.DOCX()
	if err != nil {
		fail(w, r, err)
		return
	}
	writeFile(w, mimeDOCX, name+".docx", data)
}

// ---------- acts ----------

// ownRequest lets a worker only to the requests assigned to them (dispatchers are checked by requestScope).
func (a *API) ownRequest(r *http.Request) (int64, error) {
	id, err := idParam(r)
	if err != nil {
		return 0, err
	}
	if actor := actorFrom(r.Context()); actor.Role == domain.RoleWorker {
		req, err := a.svc.GetRequest(r.Context(), id)
		if err != nil {
			return 0, err
		}
		if req.AssigneeID == nil || *req.AssigneeID != actor.ID {
			return 0, service.ErrNotFound
		}
	}
	return id, nil
}

// staffAct: GET /requests/{id}/acts/{kind}?format=docx — the paper; without the format — a page for printing.
func (a *API) staffAct(w http.ResponseWriter, r *http.Request) {
	id, err := a.ownRequest(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	kind := chi.URLParam(r, "kind")
	doc, err := a.svc.ActDoc(r.Context(), id, kind)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeDoc(w, r, doc, fmt.Sprintf("%s_%d", map[string]string{service.ActDefect: "defect_act", service.ActCompletion: "work_act"}[kind], id), r.URL.Query().Get("format"))
}

func (a *API) staffActSave(w http.ResponseWriter, r *http.Request) {
	id, err := a.ownRequest(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.ActInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SaveAct(r.Context(), actorFrom(r.Context()), id, chi.URLParam(r, "kind"), in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffActsZip(w http.ResponseWriter, r *http.Request) {
	f, err := a.reportFilter(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	data, err := a.svc.ActsZip(r.Context(), f, kind)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeFile(w, "application/zip", fmt.Sprintf("acts_%s_%s_%s.zip", kind, f.From.Format("2006-01-02"), f.To.AddDate(0, 0, -1).Format("2006-01-02")), data)
}

// ---------- table reports ----------

// tableReport: GET /reports/tables/{kind} (JSON) or {kind}.xlsx, with the period and the filters of the reports
// plus staffId and warehouse ("" all, "0" common, "N" of a complex, "hands").
func (a *API) tableReport(w http.ResponseWriter, r *http.Request) {
	f, err := a.reportFilter(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	q := r.URL.Query()
	tf := service.TableFilter{ReportFilter: f, Warehouse: q.Get("warehouse")}
	tf.StaffID, _ = strconv.ParseInt(q.Get("staffId"), 10, 64)
	kind, excel := strings.CutSuffix(chi.URLParam(r, "kind"), ".xlsx")
	rep, err := a.svc.TableReport(r.Context(), kind, tf)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !excel {
		writeJSON(w, http.StatusOK, rep)
		return
	}
	data, err := rep.XLSX(a.svc.Config().Location)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeFile(w, mimeXLSX, fmt.Sprintf("%s_%s_%s.xlsx", kind, rep.From, rep.To), data)
}

func (a *API) timesheetMark(w http.ResponseWriter, r *http.Request) {
	var in service.TimesheetMark
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetTimesheetMark(r.Context(), actorFrom(r.Context()), in, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- subscribers ----------

func (a *API) subscriberFilter(r *http.Request) (service.SubscriberFilter, error) {
	q := r.URL.Query()
	f := service.SubscriberFilter{Query: q.Get("q"), Entrance: strings.TrimSpace(q.Get("entrance")), Number: strings.TrimSpace(q.Get("number")), Kind: q.Get("kind"),
		Role: q.Get("role"), Language: q.Get("language"), Sort: q.Get("sort"), Scope: scopeFrom(r.Context())}
	f.ComplexID, _ = strconv.ParseInt(q.Get("complexId"), 10, 64)
	f.HouseID, _ = strconv.ParseInt(q.Get("houseId"), 10, 64)
	var bad error
	intOf := func(key string) *int {
		v := strings.TrimSpace(q.Get(key))
		if v == "" {
			return nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			bad = service.ValidationError{Msg: "Фильтр: «" + v + "» — не целое число"}
			return nil
		}
		return &n
	}
	floatOf := func(key string) *float64 {
		v := strings.TrimSpace(q.Get(key))
		if v == "" {
			return nil
		}
		n, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64)
		if err != nil {
			bad = service.ValidationError{Msg: "Фильтр: «" + v + "» — не число"}
			return nil
		}
		return &n
	}
	boolOf := func(key string) *bool {
		switch q.Get(key) {
		case "yes":
			v := true
			return &v
		case "no":
			v := false
			return &v
		}
		return nil
	}
	dayOf := func(key string, add int) *time.Time {
		v := q.Get(key)
		if v == "" {
			return nil
		}
		d, err := time.ParseInLocation("2006-01-02", v, a.svc.Config().Location)
		if err != nil {
			bad = service.ValidationError{Msg: "Дата: ГГГГ-ММ-ДД"}
			return nil
		}
		d = d.AddDate(0, 0, add)
		return &d
	}
	f.FloorFrom, f.FloorTo = intOf("floorFrom"), intOf("floorTo")
	f.AreaFrom, f.AreaTo = floatOf("areaFrom"), floatOf("areaTo")
	f.InBot, f.Verified, f.Consent, f.Blocked = boolOf("inBot"), boolOf("verified"), boolOf("consent"), boolOf("blocked")
	f.HasCadastre, f.HasPhone, f.HasOpen, f.HasDebt = boolOf("hasCadastre"), boolOf("hasPhone"), boolOf("hasOpen"), boolOf("hasDebt")
	f.RegisteredFrom, f.RegisteredTo = dayOf("registeredFrom", 0), dayOf("registeredTo", 1)
	if n := intOf("requestsFrom"); n != nil {
		f.RequestsFrom = *n
	}
	return f, bad
}

func (a *API) subscribers(w http.ResponseWriter, r *http.Request) {
	f, err := a.subscriberFilter(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	f.Limit = 100
	f.Offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	t, total, err := a.svc.Subscribers(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "limit": f.Limit, "table": t})
}

func (a *API) subscribersXLSX(w http.ResponseWriter, r *http.Request) {
	f, err := a.subscriberFilter(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	t, _, err := a.svc.Subscribers(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	data, err := service.TableReport{Tables: []service.Table{t}}.XLSX(a.svc.Config().Location)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeFile(w, mimeXLSX, "subscribers_"+time.Now().In(a.svc.Config().Location).Format("2006-01-02")+".xlsx", data)
}

func (a *API) premiseCadastre(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Numbers []string `json:"numbers"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetCadastre(r.Context(), actorFrom(r.Context()), id, body.Numbers, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- warehouse documents ----------

// stockPeriod reads ?month=YYYY-MM or ?from=&to= (inclusive days); without them — the current month.
func (a *API) stockPeriod(r *http.Request) (from, to time.Time, err error) {
	loc := a.svc.Config().Location
	q := r.URL.Query()
	if f, t := q.Get("from"), q.Get("to"); f != "" || t != "" {
		from, err1 := time.ParseInLocation("2006-01-02", f, loc)
		to, err2 := time.ParseInLocation("2006-01-02", t, loc)
		if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
			return from, to, service.ValidationError{Msg: "Укажите период до года: дата начала не позже даты конца"}
		}
		return from, to.AddDate(0, 0, 1), nil
	}
	month := q.Get("month")
	if month == "" {
		month = time.Now().In(loc).Format("2006-01")
	}
	from, err = time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return from, to, service.ValidationError{Msg: "Месяц: ГГГГ-ММ"}
	}
	return from, from.AddDate(0, 1, 0), nil
}

func (a *API) stockDocs(w http.ResponseWriter, r *http.Request) {
	from, to, err := a.stockPeriod(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	q := r.URL.Query()
	f := service.StockDocFilter{From: from, To: to.AddDate(0, 0, -1), Kind: q.Get("kind"), Query: q.Get("q")}
	if v, err := strconv.ParseInt(q.Get("warehouse"), 10, 64); err == nil {
		f.Warehouse = &v
	}
	list, err := a.svc.StockDocs(r.Context(), f, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	pending, err := a.svc.PendingStockDocs(r.Context(), from, to, q.Get("perDay") == "1", scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"docs": list, "pending": pending})
}

func (a *API) stockDocCreate(w http.ResponseWriter, r *http.Request) {
	var in service.StockDocInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	ref, err := a.svc.CreateStockDoc(r.Context(), claimsFrom(r.Context()).ID, in, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ref)
}

// stockDocsFromMoves makes documents for the quick operations of the period that have none.
func (a *API) stockDocsFromMoves(w http.ResponseWriter, r *http.Request) {
	from, to, err := a.stockPeriod(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	list, err := a.svc.DocumentMoves(r.Context(), claimsFrom(r.Context()).ID, from, to, r.URL.Query().Get("perDay") == "1", scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) stockDoc(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	d, err := a.svc.StockDoc(r.Context(), id, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *API) stockDocPaper(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	doc, err := a.svc.StockDocPaper(r.Context(), id, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeDoc(w, r, doc, fmt.Sprintf("waybill_%d", id), r.URL.Query().Get("format"))
}

func (a *API) stockCount(w http.ResponseWriter, r *http.Request) {
	var in service.CountInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	res, err := a.svc.CountStock(r.Context(), claimsFrom(r.Context()).ID, in, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ---------- codes and labels ----------

func (a *API) scan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	res, err := a.svc.Scan(r.Context(), claimsFrom(r.Context()).ID, body.Code)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *API) itemCodes(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.ItemCodes(r.Context(), r.URL.Query().Get("unbound") == "1")
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) codeBind(w http.ResponseWriter, r *http.Request) {
	var in service.BindInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.BindCode(r.Context(), in, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) codeDelete(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err == nil {
		err = a.svc.DeleteCode(r.Context(), id)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) labels(w http.ResponseWriter, r *http.Request) {
	var in service.LabelInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	page, err := a.svc.LabelsPage(r.Context(), in, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeFile(w, mimeHTML, "", page)
}

func (a *API) invToolUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.ToolInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdateTool(r.Context(), id, in, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- privacy ----------

// publicPrivacy serves the current policy without signing in: people read it before they register.
func (a *API) publicPrivacy(w http.ResponseWriter, r *http.Request) {
	p, err := a.svc.Privacy(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, http.StatusOK, p)
}

func (a *API) residentPrivacyAccept(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version int `json:"version"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.AcceptPrivacy(r.Context(), claimsFrom(r.Context()).ID, body.Version, "app"); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentPrivacyRevoke(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.RevokePrivacy(r.Context(), claimsFrom(r.Context()).ID); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requireConsent closes the resident API until the current privacy policy is accepted.
func (a *API) requireConsent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := a.svc.PrivacyAccepted(r.Context(), claimsFrom(r.Context()).ID)
		if err != nil {
			fail(w, r, err)
			return
		}
		if !ok {
			writeError(w, http.StatusForbidden, "privacy_required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) adminPrivacy(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.PolicyVersions(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminPrivacyPublish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Uz string `json:"uz"`
		Ru string `json:"ru"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	v, err := a.svc.PublishPolicy(r.Context(), actorFrom(r.Context()), body.Uz, body.Ru)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int{"version": v})
}
