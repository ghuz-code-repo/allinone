package api

import (
	"net/http"

	"allinone/backend/internal/service"
)

func (a *API) staffMarkPaid(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Method string `json:"method"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.MarkPaid(r.Context(), id, actorFrom(r.Context()), body.Method); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminCatalog(w http.ResponseWriter, r *http.Request) {
	nodes, err := a.svc.CatalogFlat(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, nodes)
}

func (a *API) adminCatalogCreate(w http.ResponseWriter, r *http.Request) {
	var in service.CatalogInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateCatalogNode(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) adminCatalogUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.CatalogInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdateCatalogNode(r.Context(), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminPrices(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.PriceList(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) adminPriceCreate(w http.ResponseWriter, r *http.Request) {
	var in service.PriceInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreatePrice(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) adminPriceUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.PriceInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdatePrice(r.Context(), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
