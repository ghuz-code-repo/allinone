package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"allinone/backend/internal/service"
)

func (a *API) residentHouses(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.ResidentHouses(r.Context(), claimsFrom(r.Context()).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminHouseInfo(w http.ResponseWriter, r *http.Request) {
	houseID, _ := strconv.ParseInt(r.URL.Query().Get("houseId"), 10, 64)
	list, err := a.svc.HouseInfoAdmin(r.Context(), houseID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminHouseInfoCreate(w http.ResponseWriter, r *http.Request) {
	var in service.HouseInfoInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	id, err := a.svc.CreateHouseInfo(r.Context(), actorFrom(r.Context()), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) adminHouseInfoUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in service.HouseInfoInput
	if err := readJSON(r, &in); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.UpdateHouseInfo(r.Context(), actorFrom(r.Context()), id, in); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminHouseInfoDelete(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.DeleteHouseInfo(r.Context(), id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) adminHouseAddresses(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.HouseAddresses(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) adminHouseAddress(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Name     *string `json:"name"` // omitted = keep the name
		City     string  `json:"city"`
		Street   string  `json:"street"`
		Building string  `json:"building"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetHouseAddress(r.Context(), id, body.Name, body.City, body.Street, body.Building); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// adminMediaUpload attaches one file to a FAQ answer or a "My house" section:
// POST /staff/admin/media?owner=faq|house_info&ownerId=N, multipart field "file".
// The file is streamed to disk, not held in memory.
func (a *API) adminMediaUpload(w http.ResponseWriter, r *http.Request) {
	owner := r.URL.Query().Get("owner")
	ownerID, _ := strconv.ParseInt(r.URL.Query().Get("ownerId"), 10, 64)
	if ownerID <= 0 {
		fail(w, r, service.ValidationError{Msg: "Сначала сохраните раздел"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, service.MaxMediaBytes+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		fail(w, r, service.ValidationError{Msg: "Некорректная форма"})
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			fail(w, r, service.ValidationError{Msg: "Файл не получен"})
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		m, err := a.svc.AddMedia(r.Context(), owner, ownerID, part.FileName(), part)
		part.Close()
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				err = service.ValidationError{Msg: fmt.Sprintf("Файл больше %d МБ", service.MaxMediaBytes>>20)}
			}
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, m)
		return
	}
}

func (a *API) adminMediaDelete(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.DeleteMedia(r.Context(), chi.URLParam(r, "id")); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
