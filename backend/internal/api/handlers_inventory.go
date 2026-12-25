package api

import (
	"net/http"
	"strconv"

	"allinone/backend/internal/service"
)

func (a *API) invMaterials(w http.ResponseWriter, r *http.Request) {
	items, err := a.svc.Materials(r.Context(), scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) invMaterialCreate(w http.ResponseWriter, r *http.Request) {
	var in service.MaterialInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateMaterial(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) invMaterialUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.MaterialInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdateMaterial(r.Context(), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) invMove(w http.ResponseWriter, r *http.Request) {
	var in service.MoveInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.MoveStock(r.Context(), claimsFrom(r.Context()).ID, in, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// invMin sets the minimum of a material in a warehouse: {complexId (0 = common), minQty}.
func (a *API) invMin(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		ComplexID int64   `json:"complexId"`
		MinQty    float64 `json:"minQty"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetComplexMin(r.Context(), scopeFrom(r.Context()), id, body.ComplexID, body.MinQty); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) invHoldings(w http.ResponseWriter, r *http.Request) {
	holder, _ := strconv.ParseInt(r.URL.Query().Get("staffId"), 10, 64)
	items, err := a.svc.Holdings(r.Context(), holder, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) invTools(w http.ResponseWriter, r *http.Request) {
	holder, _ := strconv.ParseInt(r.URL.Query().Get("staffId"), 10, 64)
	items, err := a.svc.Tools(r.Context(), holder, r.URL.Query().Get("all") == "1", scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) invToolCreate(w http.ResponseWriter, r *http.Request) {
	var in service.ToolInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateTool(r.Context(), in, scopeFrom(r.Context()))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) invToolMove(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.ToolMoveInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.MoveTool(r.Context(), claimsFrom(r.Context()).ID, id, in, scopeFrom(r.Context())); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// myInventory: materials and tools on the signed-in staff member's hands (worker app).
func (a *API) myInventory(w http.ResponseWriter, r *http.Request) {
	me := claimsFrom(r.Context()).ID
	materials, err := a.svc.Holdings(r.Context(), me, service.Scope{})
	if err != nil {
		fail(w, r, err)
		return
	}
	tools, err := a.svc.Tools(r.Context(), me, false, service.Scope{})
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"materials": materials, "tools": tools})
}
