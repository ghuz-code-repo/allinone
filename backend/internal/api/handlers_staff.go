package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/service"
)

func (a *API) staffMe(w http.ResponseWriter, r *http.Request) {
	st, err := a.svc.GetStaff(r.Context(), claimsFrom(r.Context()).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *API) staffLanguage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetStaffLanguage(r.Context(), claimsFrom(r.Context()).ID, body.Language); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffTelegramLink(w http.ResponseWriter, r *http.Request) {
	link, err := a.svc.MyTelegramLink(r.Context(), claimsFrom(r.Context()).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"link": link})
}

func (a *API) staffRequests(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := service.ListFilter{Query: q.Get("q")}
	if s := q.Get("status"); s != "" {
		f.Statuses = strings.Split(s, ",")
	}
	actor := actorFrom(r.Context())
	if actor.Role == domain.RoleWorker {
		f.AssigneeID = actor.ID // a worker sees only own requests
	} else {
		f.Scope = scopeFrom(r.Context()) // a dispatcher sees only the complexes they serve
		if v, err := strconv.ParseInt(q.Get("assigneeId"), 10, 64); err == nil {
			f.AssigneeID = v
		}
		if v, err := strconv.ParseInt(q.Get("complexId"), 10, 64); err == nil {
			f.ComplexID = v
		}
	}
	list, err := a.svc.ListRequests(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	if actor.Role == domain.RoleWorker {
		for i := range list {
			hideClosedContacts(&list[i])
		}
	}
	writeJSON(w, http.StatusOK, list)
}

// hideClosedContacts removes resident contacts from finished requests for workers (data minimization).
func hideClosedContacts(r *service.Request) {
	if domain.Status(r.Status).Open() {
		return
	}
	r.ResidentPhone, r.ContactPhone = nil, nil
}

func (a *API) staffRequest(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	d, err := a.svc.RequestDetail(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	actor := actorFrom(r.Context())
	if actor.Role == domain.RoleWorker {
		if d.AssigneeID == nil || *d.AssigneeID != actor.ID {
			fail(w, r, service.ErrNotFound)
			return
		}
		hideClosedContacts(&d.Request)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"request":       d,
		"workerActions": domain.WorkerActions(domain.Status(d.Status), deref(d.WorkStage)),
	})
}

func (a *API) staffAction(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.TransitionInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.Transition(r.Context(), id, actorFrom(r.Context()), in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// staffControl lists closed requests for the dispatcher's review: ?day=YYYY-MM-DD (default today) or ?unchecked=1.
func (a *API) staffControl(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := a.svc.Control(r.Context(), q.Get("day"), q.Get("unchecked") == "1", scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// staffCheck marks a closed request as reviewed; a remark (optional) goes to the worker.
func (a *API) staffCheck(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Remark string `json:"remark"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.CheckRequest(r.Context(), actorFrom(r.Context()), id, body.Remark); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// staffPhotos uploads "before"/"after" photos. Workers may upload only to their own active requests.
func (a *API) staffPhotos(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	req, err := a.svc.GetRequest(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	actor := actorFrom(r.Context())
	if actor.Role == domain.RoleWorker && (req.AssigneeID == nil || *req.AssigneeID != actor.ID) {
		fail(w, r, service.ErrNotFound)
		return
	}
	if !domain.Status(req.Status).Open() {
		fail(w, r, service.ErrConflict)
		return
	}
	if err := r.ParseMultipartForm(maxPhotos * maxPhotoBytes); err != nil {
		fail(w, r, service.ValidationError{Msg: "Некорректная форма"})
		return
	}
	kind := r.FormValue("kind")
	if kind != "before" && kind != "after" {
		fail(w, r, service.ValidationError{Msg: "kind: before | after"})
		return
	}
	photos, err := readPhotos(r.MultipartForm)
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(photos) == 0 {
		fail(w, r, service.ValidationError{Msg: "Нет фото"})
		return
	}
	if err := a.saveUploads(r, id, kind, photos); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffCreateRequest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PremiseID     int64  `json:"premiseId"`
		CatalogNodeID int64  `json:"catalogNodeId"`
		Description   string `json:"description"`
		ContactPhone  string `json:"contactPhone"`
		Priority      string `json:"priority"`
		Source        string `json:"source"`
		Other         bool   `json:"other"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if body.PremiseID == 0 {
		fail(w, r, service.ValidationError{Msg: "Выберите помещение"})
		return
	}
	if ok, err := a.svc.PremiseInScope(r.Context(), scopeFrom(r.Context()), body.PremiseID); err != nil || !ok {
		if err == nil {
			err = service.ValidationError{Msg: "Помещение не найдено в ваших ЖК"}
		}
		fail(w, r, err)
		return
	}
	staffID := claimsFrom(r.Context()).ID
	in := service.CreateInput{
		PremiseID:    body.PremiseID,
		Description:  body.Description,
		ContactPhone: body.ContactPhone,
		Priority:     body.Priority,
		Source:       "phone",
		StaffID:      &staffID,
		Other:        body.Other,
	}
	if body.Source == "staff" {
		in.Source = "staff"
	}
	if body.CatalogNodeID > 0 {
		in.CatalogNodeID = &body.CatalogNodeID
	}
	id, err := a.svc.CreateRequest(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) staffWorkers(w http.ResponseWriter, r *http.Request) {
	// workers of the dispatcher's complexes; ?complexId= — only those serving that complex (assignment of a request)
	complexID, _ := strconv.ParseInt(r.URL.Query().Get("complexId"), 10, 64)
	list, err := a.svc.ListStaff(r.Context(), "worker", scopeFrom(r.Context()), complexID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) staffPremises(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.SearchPremises(r.Context(), r.URL.Query().Get("q"), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) staffVerifications(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.ListVerifications(r.Context(), r.URL.Query().Get("status"), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) staffResolveVerification(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.ResolveInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.ResolveVerification(r.Context(), id, claimsFrom(r.Context()).ID, in, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- admin ----------

func (a *API) adminImport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		fail(w, r, service.ValidationError{Msg: "Некорректная форма"})
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		fail(w, r, service.ValidationError{Msg: "Прикрепите CSV-файл"})
		return
	}
	defer f.Close()
	res, err := a.svc.ImportRegistry(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *API) adminStaffList(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.ListStaff(r.Context(), "", service.Scope{}, 0)
	if err != nil {
		fail(w, r, err)
		return
	}
	locks, err := a.svc.StaffLocks(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	type row struct {
		service.Staff
		LockedUntil *time.Time `json:"lockedUntil,omitempty"` // too many wrong passwords or codes
	}
	out := make([]row, 0, len(list))
	for _, st := range list {
		x := row{Staff: st}
		if until, ok := locks[st.ID]; ok {
			x.LockedUntil = &until
		}
		out = append(out, x)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) adminStaffCreate(w http.ResponseWriter, r *http.Request) {
	var in service.StaffInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateStaff(r.Context(), actorFrom(r.Context()), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) adminStaffUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.StaffInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdateStaff(r.Context(), actorFrom(r.Context()), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminStaffActive(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if id == claimsFrom(r.Context()).ID {
		fail(w, r, service.ValidationError{Msg: "Нельзя отключить себя"})
		return
	}
	var body struct {
		Active bool `json:"active"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetStaffActive(r.Context(), actorFrom(r.Context()), id, body.Active); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminStaffTelegramLink issues a binding link for any staff member, so the admin can send it to them.
func (a *API) adminStaffTelegramLink(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if _, err := a.svc.GetStaff(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	link, err := a.svc.StaffTelegramLink(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"link": link})
}

func (a *API) adminStaffTelegramUnlink(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UnlinkStaffTelegram(r.Context(), actorFrom(r.Context()), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffAddPremise(w http.ResponseWriter, r *http.Request) {
	var in service.PremiseInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if ok, err := a.svc.HouseInScope(r.Context(), scopeFrom(r.Context()), in.HouseID); err != nil || !ok {
		if err == nil {
			err = service.ValidationError{Msg: "Выберите дом"}
		}
		fail(w, r, err)
		return
	}
	p, err := a.svc.AddPremise(r.Context(), actorFrom(r.Context()), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
