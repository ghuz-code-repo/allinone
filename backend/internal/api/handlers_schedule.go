package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"allinone/backend/internal/service"
)

func (a *API) schedule(w http.ResponseWriter, r *http.Request) {
	day := time.Now().In(a.svc.Config().Location)
	if v := r.URL.Query().Get("date"); v != "" {
		d, err := time.ParseInLocation("2006-01-02", v, a.svc.Config().Location)
		if err != nil {
			writeError(w, http.StatusBadRequest, "date: YYYY-MM-DD")
			return
		}
		day = d
	}
	sc, err := a.svc.Schedule(r.Context(), day, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sc)
}

func (a *API) scheduleVisit(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.VisitInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.ScheduleVisit(r.Context(), id, actorFrom(r.Context()), in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) unscheduleVisit(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UnscheduleVisit(r.Context(), id, actorFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) absences(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Absences(r.Context(), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) absenceCreate(w http.ResponseWriter, r *http.Request) {
	var in service.AbsenceInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if !a.staffAllowed(w, r, in.StaffID) {
		return
	}
	id, err := a.svc.AddAbsence(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) absenceDelete(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.DeleteAbsence(r.Context(), id, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) holidays(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Holidays(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) holidaySet(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Day   string `json:"day"`
		Title string `json:"title"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetHoliday(r.Context(), body.Day, body.Title); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) holidayDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.DeleteHoliday(r.Context(), chi.URLParam(r, "day")); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffShift(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.ShiftInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if !a.staffAllowed(w, r, id) {
		return
	}
	if err := a.svc.SetShift(r.Context(), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// staffAllowed answers 404 when a dispatcher touches a staff member of complexes they do not serve.
func (a *API) staffAllowed(w http.ResponseWriter, r *http.Request, staffID int64) bool {
	ok, err := a.svc.StaffInScope(r.Context(), scopeFrom(r.Context()), staffID)
	if err == nil && !ok {
		err = service.ErrNotFound
	}
	if err != nil {
		fail(w, r, err)
		return false
	}
	return true
}

// autoplanRequest hands a request back to the planner and plans it now.
func (a *API) autoplanRequest(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	planned, note, err := a.svc.PlanAgain(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"planned": planned, "note": note})
}
