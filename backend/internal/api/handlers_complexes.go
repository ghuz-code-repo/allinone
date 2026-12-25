package api

import (
	"net/http"
)

// staffComplexes lists the residential complexes the staff member works with (administrators: all).
func (a *API) staffComplexes(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.Complexes(r.Context(), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type complexBody struct {
	Name string `json:"name"`
}

func (a *API) adminComplexCreate(w http.ResponseWriter, r *http.Request) {
	var body complexBody
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateComplex(r.Context(), body.Name)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) adminComplexRename(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body complexBody
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.RenameComplex(r.Context(), id, body.Name); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminComplexDelete(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.DeleteComplex(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminHouseComplex moves a house to another residential complex.
func (a *API) adminHouseComplex(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		ComplexID int64 `json:"complexId"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.MoveHouse(r.Context(), id, body.ComplexID); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
