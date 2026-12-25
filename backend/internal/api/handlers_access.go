package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"allinone/backend/internal/service"
)

// ---------- who has access to a premise ----------

// premiseAndPerson reads /premises/{id}/…/{person}.
func premiseAndPerson(r *http.Request) (premise, person int64, err error) {
	if premise, err = idParam(r); err != nil {
		return
	}
	person, err = strconv.ParseInt(chi.URLParam(r, "person"), 10, 64)
	if err != nil || person <= 0 {
		err = service.ValidationError{Msg: "bad id"}
	}
	return
}

func (a *API) premiseAccess(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := a.svc.PremiseAccess(r.Context(), scopeFrom(r.Context()), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) premiseAccessRevoke(w http.ResponseWriter, r *http.Request) {
	id, person, err := premiseAndPerson(r)
	if err == nil {
		err = a.svc.RevokeAccess(r.Context(), actorFrom(r.Context()), scopeFrom(r.Context()), id, person)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) premiseOwnerSave(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.OwnerInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SaveOwner(r.Context(), actorFrom(r.Context()), scopeFrom(r.Context()), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) premiseOwnerRemove(w http.ResponseWriter, r *http.Request) {
	id, person, err := premiseAndPerson(r)
	if err == nil {
		err = a.svc.RemoveOwner(r.Context(), actorFrom(r.Context()), scopeFrom(r.Context()), id, person)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentBlocked(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Blocked bool   `json:"blocked"`
		Reason  string `json:"reason"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetResidentBlocked(r.Context(), actorFrom(r.Context()), scopeFrom(r.Context()), id, body.Blocked, body.Reason); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) blockedResidents(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.BlockedResidents(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// ---------- sessions and the journal ----------

func (a *API) staffEndSessions(w http.ResponseWriter, r *http.Request) {
	a.endSessions(w, r, claimsFrom(r.Context()).ID)
}

func (a *API) adminStaffEndSessions(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	a.endSessions(w, r, id)
}

func (a *API) endSessions(w http.ResponseWriter, r *http.Request, id int64) {
	if err := a.svc.EndSessions(r.Context(), actorFrom(r.Context()), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminStaffUnlock(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UnlockStaff(r.Context(), actorFrom(r.Context()), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) accessLog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := service.AccessLogFilter{Group: q.Get("group"), Query: q.Get("q"), Limit: 100}
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	day := func(key string, add int) (*time.Time, error) {
		if q.Get(key) == "" {
			return nil, nil
		}
		d, err := time.ParseInLocation("2006-01-02", q.Get(key), a.svc.Config().Location)
		if err != nil {
			return nil, service.ValidationError{Msg: "Дата: ГГГГ-ММ-ДД"}
		}
		d = d.AddDate(0, 0, add)
		return &d, nil
	}
	var err error
	if f.From, err = day("from", 0); err == nil {
		f.To, err = day("to", 1)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	t, total, err := a.svc.AccessLog(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "limit": f.Limit, "table": t})
}
