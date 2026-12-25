package api

import (
	"net/http"
	"strconv"
	"time"

	"allinone/backend/internal/service"
)

// ---------- resident ----------

func (a *API) residentIncidents(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.ResidentIncidents(r.Context(), claimsFrom(r.Context()).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) residentFollowIncident(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.FollowIncident(r.Context(), claimsFrom(r.Context()).ID, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentSimilar(w http.ResponseWriter, r *http.Request) {
	premise, _ := strconv.ParseInt(r.URL.Query().Get("premiseId"), 10, 64)
	node, _ := strconv.ParseInt(r.URL.Query().Get("nodeId"), 10, 64)
	list, err := a.svc.SimilarRequests(r.Context(), claimsFrom(r.Context()).ID, premise, node)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) residentFollowRequest(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.FollowRequest(r.Context(), claimsFrom(r.Context()).ID, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) faq(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.FAQ(r.Context(), false)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// ---------- staff ----------

func (a *API) staffIncidents(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Incidents(r.Context(), r.URL.Query().Get("all") == "1", scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) staffIncidentCreate(w http.ResponseWriter, r *http.Request) {
	var in service.IncidentInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateIncident(r.Context(), actorFrom(r.Context()), in, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) staffIncidentResolve(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		ResolutionUz string `json:"resolutionUz"`
		ResolutionRu string `json:"resolutionRu"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.IncidentInScope(r.Context(), scopeFrom(r.Context()), id); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.ResolveIncident(r.Context(), actorFrom(r.Context()), id, body.ResolutionUz, body.ResolutionRu); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffIncidentAttach(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		RequestIDs []int64 `json:"requestIds"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.IncidentInScope(r.Context(), scopeFrom(r.Context()), id); err != nil {
		fail(w, r, err)
		return
	}
	n, err := a.svc.AttachRequests(r.Context(), actorFrom(r.Context()), id, body.RequestIDs, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"attached": n})
}

func (a *API) staffIncidentDetach(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.DetachRequest(r.Context(), actorFrom(r.Context()), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) staffHouses(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Houses(r.Context(), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminFAQ(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.FAQ(r.Context(), true)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminFAQSave(w http.ResponseWriter, r *http.Request) {
	var id int64
	if r.Method == http.MethodPut {
		var err error
		if id, err = idParam(r); err != nil {
			fail(w, r, err)
			return
		}
	}
	var in service.FAQ
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.SaveFAQ(r.Context(), id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (a *API) residentSlots(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	slots, err := a.svc.ResidentSlots(r.Context(), claimsFrom(r.Context()).ID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, slots)
}

func (a *API) residentChooseSlot(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		From time.Time `json:"from"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.ChooseSlot(r.Context(), claimsFrom(r.Context()).ID, id, body.From); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
