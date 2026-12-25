package api

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"

	"allinone/backend/internal/domain"
	"allinone/backend/internal/service"
)

const (
	maxPhotos     = 5
	maxPhotoBytes = 10 << 20
)

func (a *API) residentMe(w http.ResponseWriter, r *http.Request) {
	p, err := a.svc.ResidentProfile(r.Context(), claimsFrom(r.Context()).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	st := a.svc.Settings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"profile": p, "devAuth": a.svc.Config().DevAuth,
		"dispatcherPhone": st.DispatcherPhone, "usefulLinks": st.UsefulLinks})
}

func (a *API) residentLanguage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetLanguage(r.Context(), claimsFrom(r.Context()).ID, body.Language); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// residentPhoneDev sets the phone without Telegram contact sharing — only with DEV_AUTH.
func (a *API) residentPhoneDev(w http.ResponseWriter, r *http.Request) {
	if !a.svc.Config().DevAuth {
		writeError(w, http.StatusForbidden, "share your phone via the bot")
		return
	}
	var body struct {
		Phone string `json:"phone"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.SetPhoneDev(r.Context(), claimsFrom(r.Context()).ID, body.Phone); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cadastre string `json:"cadastre"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	res, err := a.svc.LinkByCadastre(r.Context(), claimsFrom(r.Context()).ID, body.Cadastre)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *API) residentVerification(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cadastre string `json:"cadastre"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, r, err)
		return
	}
	if err := a.svc.RequestVerification(r.Context(), claimsFrom(r.Context()).ID, body.Cadastre); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "pending"})
}

func (a *API) residentRequests(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.ListRequests(r.Context(), service.ListFilter{ResidentID: claimsFrom(r.Context()).ID, Limit: 100})
	if err != nil {
		fail(w, r, err)
		return
	}
	for i := range list {
		hideControl(&list[i])
	}
	writeJSON(w, http.StatusOK, list)
}

// hideControl removes the dispatcher's control of a closed request: it is internal, the resident does not see it.
func hideControl(r *service.Request) {
	r.CheckedAt, r.CheckedByName, r.CheckRemark = nil, nil, nil
}

func (a *API) residentRequest(w http.ResponseWriter, r *http.Request) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	canSee, canAct, err := a.svc.CanResidentSee(r.Context(), claimsFrom(r.Context()).ID, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !canSee {
		fail(w, r, service.ErrNotFound)
		return
	}
	d, err := a.svc.RequestDetail(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	d.Acts = nil // the acts are papers of the staff
	if !canAct { // a neighbour following the request: status only, no photos, contacts or payment
		d.ReadOnly = true
		d.Attachments, d.PaymentLinks, d.Materials = []service.Attachment{}, []service.PaymentLink{}, []service.UsedMaterial{}
		d.ResidentName, d.ResidentPhone, d.ContactPhone = nil, nil, nil
		d.Paid, d.AgreedPrice, d.FinalPrice = false, nil, nil
		for i := range d.Events {
			if d.Events[i].ActorKind == "resident" {
				d.Events[i].ActorName, d.Events[i].Comment = nil, nil
			}
		}
	}
	// Residents see public history only: no internal comments of staff, except the ones that concern them
	// (what the worker did, why the request was cancelled, what was done about a mass incident).
	hideControl(&d.Request)
	d.Events = slices.DeleteFunc(d.Events, func(e service.Event) bool { return e.Action == "check" })
	for i := range d.Events {
		switch d.Events[i].Action {
		case "report", "cancel", "incident_resolved":
		default:
			if d.Events[i].ActorKind == "staff" {
				d.Events[i].Comment = nil
			}
		}
	}
	writeJSON(w, http.StatusOK, d)
}

type upload struct {
	mime string
	data []byte
}

// readPhotos reads up to maxPhotos images from the "photos" multipart field.
func readPhotos(form *multipart.Form) ([]upload, error) {
	files := form.File["photos"]
	if len(files) > maxPhotos {
		return nil, service.ValidationError{Msg: "Не более 5 фото"}
	}
	out := make([]upload, 0, len(files))
	for _, fh := range files {
		if fh.Size > maxPhotoBytes {
			return nil, service.ValidationError{Msg: "Фото больше 10 МБ"}
		}
		f, err := fh.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxPhotoBytes+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		mime := http.DetectContentType(data)
		if !service.IsPhotoMime(mime) { // checked before the request is created: no request without its photos
			return nil, service.ValidationError{Msg: "Допустимы только фото JPEG, PNG или WebP"}
		}
		out = append(out, upload{mime: mime, data: data})
	}
	return out, nil
}

func (a *API) saveUploads(r *http.Request, requestID int64, kind string, photos []upload) error {
	for _, p := range photos {
		if _, err := a.svc.SaveAttachment(r.Context(), requestID, kind, p.mime, bytes.NewReader(p.data)); err != nil {
			return err
		}
	}
	return nil
}

func (a *API) residentCreateRequest(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxPhotos * maxPhotoBytes); err != nil {
		fail(w, r, service.ValidationError{Msg: "Некорректная форма"})
		return
	}
	photos, err := readPhotos(r.MultipartForm)
	if err != nil {
		fail(w, r, err)
		return
	}
	premiseID, _ := strconv.ParseInt(r.FormValue("premiseId"), 10, 64)
	in := service.CreateInput{
		PremiseID:     premiseID,
		Description:   r.FormValue("description"),
		Urgent:        r.FormValue("urgent") == "yes",
		OfferAccepted: r.FormValue("offerAccepted") == "true",
		Source:        "telegram",
		PhotoCount:    len(photos),
	}
	if v, err := strconv.ParseInt(r.FormValue("catalogNodeId"), 10, 64); err == nil && v > 0 {
		in.CatalogNodeID = &v
	}
	if v, err := strconv.ParseInt(r.FormValue("serviceId"), 10, 64); err == nil && v > 0 {
		in.ServiceID = &v
	}
	in.Other = r.FormValue("other") == "true"
	residentID := claimsFrom(r.Context()).ID
	in.ResidentID = &residentID

	id, err := a.svc.CreateRequest(r.Context(), in)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := a.saveUploads(r, id, "resident", photos); err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (a *API) residentTransition(w http.ResponseWriter, r *http.Request, action domain.Action) {
	id, err := idParam(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var body struct {
		Rating  int    `json:"rating"`
		Comment string `json:"comment"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(r, &body); err != nil {
			fail(w, r, err)
			return
		}
	}
	err = a.svc.Transition(r.Context(), id, actorFrom(r.Context()),
		service.TransitionInput{Action: action, Rating: body.Rating, Comment: body.Comment})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) residentAccept(w http.ResponseWriter, r *http.Request) {
	a.residentTransition(w, r, domain.ActResidentAccept)
}

func (a *API) residentReject(w http.ResponseWriter, r *http.Request) {
	a.residentTransition(w, r, domain.ActResidentReject)
}

func (a *API) residentCancel(w http.ResponseWriter, r *http.Request) {
	a.residentTransition(w, r, domain.ActCancel)
}

func (a *API) residentPrices(w http.ResponseWriter, r *http.Request) {
	list, err := a.svc.PublicPriceList(r.Context())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
