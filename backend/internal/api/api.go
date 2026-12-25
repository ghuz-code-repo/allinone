// Package api exposes the CRM over HTTP/JSON for the Mini App, the worker app and the staff cabinet.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"allinone/backend/internal/auth"
	"allinone/backend/internal/domain"
	"allinone/backend/internal/service"
)

type API struct {
	svc    *service.Service
	signer *auth.Signer
}

func NewRouter(svc *service.Service, signer *auth.Signer) http.Handler {
	a := &API{svc: svc, signer: signer}
	r := chi.NewRouter()
	r.Use(middleware.RequestID, withClientIP, middleware.Recoverer, middleware.Timeout(60*time.Second))

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
		r.Post("/auth/telegram", a.authTelegram)
		r.Post("/auth/staff", a.authStaff)
		r.Post("/auth/staff/code", a.authStaffCode)
		r.Post("/auth/staff-telegram", a.authStaffTelegram)
		r.Get("/files/{id}", a.file)       // token in ?t= because <img> cannot send headers
		r.Get("/texts", a.appTexts)        // admin's overrides of the resident app texts
		r.Get("/privacy", a.publicPrivacy) // the privacy policy is readable before registration

		r.Group(func(r chi.Router) {
			r.Use(a.authenticate)
			r.Get("/catalog", a.catalog)

			r.Route("/resident", func(r chi.Router) {
				r.Use(requireResident)
				r.Get("/me", a.residentMe)
				r.Post("/language", a.residentLanguage)
				r.Post("/privacy/accept", a.residentPrivacyAccept)
				r.Post("/privacy/revoke", a.residentPrivacyRevoke)

				r = r.With(a.requireConsent) // everything below — only after accepting the privacy policy
				r.Post("/phone", a.residentPhoneDev)
				r.Post("/link", a.residentLink)
				r.Post("/verification", a.residentVerification)
				r.Get("/requests", a.residentRequests)
				r.Post("/requests", a.residentCreateRequest)
				r.Get("/requests/{id}", a.residentRequest)
				r.Post("/requests/{id}/accept", a.residentAccept)
				r.Post("/requests/{id}/reject", a.residentReject)
				r.Post("/requests/{id}/cancel", a.residentCancel)
				r.Post("/requests/{id}/follow", a.residentFollowRequest)
				r.Get("/requests/{id}/slots", a.residentSlots)
				r.Post("/requests/{id}/slot", a.residentChooseSlot)
				r.Get("/similar", a.residentSimilar)
				r.Get("/incidents", a.residentIncidents)
				r.Post("/incidents/{id}/follow", a.residentFollowIncident)
				r.Get("/faq", a.faq)
				r.Get("/prices", a.residentPrices)
				r.Get("/houses", a.residentHouses)
				r.Get("/reasons", a.residentReasons)
				r.Post("/requests/{id}/feedback", a.residentFeedback)
				r.Post("/requests/{id}/asap", a.residentAsap)
				r.Get("/premises/{id}/members", a.residentMembers)
				r.Post("/premises/{id}/invites", a.residentInvite)
				r.Post("/invites/accept", a.residentAcceptInvite)
				r.Delete("/premises/{id}/members/{member}", a.residentRevokeMember)
				r.Get("/payments", a.residentPayments)
			})

			r.Route("/staff", func(r chi.Router) {
				r.Use(requireStaff(domain.RoleAdmin, domain.RoleDispatcher, domain.RoleWorker))
				r.Get("/me", a.staffMe)
				r.Post("/me/telegram-link", a.staffTelegramLink)
				r.Post("/me/end-sessions", a.staffEndSessions)
				r.Post("/me/language", a.staffLanguage)
				r.Get("/me/inventory", a.myInventory)
				r.Get("/requests", a.staffRequests)
				r.With(a.requestScope).Get("/requests/{id}", a.staffRequest)
				r.With(a.requestScope).Post("/requests/{id}/action", a.staffAction)
				r.With(a.requestScope).Post("/requests/{id}/photos", a.staffPhotos)
				r.With(a.requestScope).Get("/requests/{id}/acts/{kind}", a.staffAct)
				r.With(a.requestScope).Put("/requests/{id}/acts/{kind}", a.staffActSave)
				r.Get("/reasons", a.reasons)
				r.Post("/scan", a.scan)

				r.Group(func(r chi.Router) {
					r.Use(requireStaff(domain.RoleAdmin, domain.RoleDispatcher))
					r.Post("/requests", a.staffCreateRequest)
					r.Get("/dashboard", a.staffDashboard)
					r.Get("/reports", a.staffReport)
					r.Get("/reports/export.csv", a.staffReportCSV)
					r.Get("/reports/house-works.csv", a.staffHouseWorksCSV)
					r.Get("/reports/tables/{kind}", a.tableReport)
					r.Put("/reports/timesheet", a.timesheetMark)
					r.Get("/reports/acts.zip", a.staffActsZip)
					r.Get("/subscribers", a.subscribers)
					r.Get("/subscribers.xlsx", a.subscribersXLSX)
					r.Put("/premises/{id}/cadastre", a.premiseCadastre)
					r.Get("/premises/{id}/access", a.premiseAccess)
					r.Delete("/premises/{id}/access/{person}", a.premiseAccessRevoke)
					r.Post("/premises/{id}/owners", a.premiseOwnerSave)
					r.Delete("/premises/{id}/owners/{person}", a.premiseOwnerRemove)
					r.Post("/residents/{id}/blocked", a.residentBlocked)
					r.Get("/workers", a.staffWorkers)
					r.Get("/premises", a.staffPremises)
					r.Post("/premises", a.staffAddPremise)
					r.Get("/verifications", a.staffVerifications)
					r.Post("/verifications/{id}", a.staffResolveVerification)
					r.With(a.requestScope).Post("/requests/{id}/payment", a.staffMarkPaid)
					r.Get("/control", a.staffControl)
					r.With(a.requestScope).Post("/requests/{id}/check", a.staffCheck)
					r.Get("/complexes", a.staffComplexes)
					r.Get("/incidents", a.staffIncidents)
					r.Post("/incidents", a.staffIncidentCreate)
					r.Post("/incidents/{id}/resolve", a.staffIncidentResolve)
					r.Post("/incidents/{id}/requests", a.staffIncidentAttach)
					r.With(a.requestScope).Delete("/requests/{id}/incident", a.staffIncidentDetach)
					r.Get("/houses", a.staffHouses)
					r.Get("/schedule", a.schedule)
					r.With(a.requestScope).Post("/requests/{id}/visit", a.scheduleVisit)
					r.With(a.requestScope).Delete("/requests/{id}/visit", a.unscheduleVisit)
					r.With(a.requestScope).Post("/requests/{id}/autoplan", a.autoplanRequest)
					r.Get("/absences", a.absences)
					r.Post("/absences", a.absenceCreate)
					r.Delete("/absences/{id}", a.absenceDelete)
					r.Get("/holidays", a.holidays)
					r.Post("/holidays", a.holidaySet)
					r.Delete("/holidays/{day}", a.holidayDelete)
					r.Put("/staff/{id}/shift", a.staffShift)
					r.Get("/inventory/materials", a.invMaterials)
					r.Post("/inventory/materials", a.invMaterialCreate)
					r.Put("/inventory/materials/{id}", a.invMaterialUpdate)
					r.Put("/inventory/materials/{id}/min", a.invMin)
					r.Post("/inventory/moves", a.invMove)
					r.Get("/inventory/holdings", a.invHoldings)
					r.Get("/inventory/tools", a.invTools)
					r.Post("/inventory/tools", a.invToolCreate)
					r.Put("/inventory/tools/{id}", a.invToolUpdate)
					r.Post("/inventory/tools/{id}/move", a.invToolMove)
					r.Get("/inventory/docs", a.stockDocs)
					r.Post("/inventory/docs", a.stockDocCreate)
					r.Post("/inventory/docs/from-moves", a.stockDocsFromMoves)
					r.Get("/inventory/docs/{id}", a.stockDoc)
					r.Get("/inventory/docs/{id}/paper", a.stockDocPaper)
					r.Post("/inventory/count", a.stockCount)
					r.Get("/inventory/codes", a.itemCodes)
					r.Post("/inventory/codes", a.codeBind)
					r.Delete("/inventory/codes/{id}", a.codeDelete)
					r.Post("/inventory/labels", a.labels)
				})

				r.Group(func(r chi.Router) {
					r.Use(requireStaff(domain.RoleAdmin))
					r.Post("/admin/import", a.adminImport)
					r.Get("/admin/staff", a.adminStaffList)
					r.Post("/admin/staff", a.adminStaffCreate)
					r.Put("/admin/staff/{id}", a.adminStaffUpdate)
					r.Post("/admin/staff/{id}/active", a.adminStaffActive)
					r.Post("/admin/staff/{id}/unlock", a.adminStaffUnlock)
					r.Post("/admin/staff/{id}/end-sessions", a.adminStaffEndSessions)
					r.Get("/admin/access-log", a.accessLog)
					r.Get("/admin/blocked-residents", a.blockedResidents)
					r.Post("/admin/staff/{id}/telegram-link", a.adminStaffTelegramLink)
					r.Post("/admin/staff/{id}/telegram-unlink", a.adminStaffTelegramUnlink)
					r.Get("/admin/catalog", a.adminCatalog)
					r.Post("/admin/catalog", a.adminCatalogCreate)
					r.Put("/admin/catalog/{id}", a.adminCatalogUpdate)
					r.Get("/admin/billing", a.adminBillingSummary)
					r.Post("/admin/billing/journal.csv", a.adminExportJournal)
					r.Get("/admin/faq", a.adminFAQ)
					r.Post("/admin/faq", a.adminFAQSave)
					r.Put("/admin/faq/{id}", a.adminFAQSave)
					r.Get("/admin/prices", a.adminPrices)
					r.Post("/admin/prices", a.adminPriceCreate)
					r.Put("/admin/prices/{id}", a.adminPriceUpdate)
					r.Get("/admin/settings", a.adminSettings)
					r.Get("/admin/privacy", a.adminPrivacy)
					r.Post("/admin/privacy", a.adminPrivacyPublish)
					r.Get("/admin/house-info", a.adminHouseInfo)
					r.Post("/admin/house-info", a.adminHouseInfoCreate)
					r.Put("/admin/house-info/{id}", a.adminHouseInfoUpdate)
					r.Delete("/admin/house-info/{id}", a.adminHouseInfoDelete)
					r.Post("/admin/media", a.adminMediaUpload)
					r.Delete("/admin/media/{id}", a.adminMediaDelete)
					r.Get("/admin/houses", a.adminHouseAddresses)
					r.Put("/admin/houses/{id}/address", a.adminHouseAddress)
					r.Put("/admin/houses/{id}/complex", a.adminHouseComplex)
					r.Post("/admin/complexes", a.adminComplexCreate)
					r.Put("/admin/complexes/{id}", a.adminComplexRename)
					r.Delete("/admin/complexes/{id}", a.adminComplexDelete)
					r.Put("/admin/settings", a.adminSettingsSave)
					r.Post("/admin/reasons", a.adminReasonCreate)
					r.Put("/admin/reasons/{id}", a.adminReasonUpdate)
					r.Get("/admin/texts/bot", a.adminBotTexts)
					r.Post("/admin/texts", a.adminTextSave)
				})
			})
		})
	})
	return r
}

// ---------- auth middleware ----------

type ctxKey struct{}

type scopeKey struct{}

// scopeFrom returns the residential complexes the staff member works with (administrators: all).
func scopeFrom(ctx context.Context) service.Scope {
	sc, _ := ctx.Value(scopeKey{}).(service.Scope)
	return sc
}

// requestScope answers 404 to a dispatcher opening a request of a complex they do not serve.
// Workers are limited to their own requests by the handlers.
func (a *API) requestScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if domain.Role(claimsFrom(r.Context()).Role) == domain.RoleDispatcher {
			id, err := idParam(r)
			if err != nil {
				fail(w, r, err)
				return
			}
			if err := a.svc.RequestInScope(r.Context(), scopeFrom(r.Context()), id); err != nil {
				fail(w, r, err)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func claimsFrom(ctx context.Context) auth.Claims {
	c, _ := ctx.Value(ctxKey{}).(auth.Claims)
	return c
}

var (
	errSessionOver     = errors.New("unauthorized")
	errResidentBlocked = errors.New("blocked")
)

// identify checks the token and that the person may still work: a signature alone is not enough, because
// the session of a dismissed employee or a blocked resident must end at once. Files are served through it too.
func (a *API) identify(ctx context.Context, token string) (context.Context, error) {
	c, err := a.signer.Parse(token)
	if err != nil {
		return ctx, errSessionOver
	}
	switch c.Kind {
	case auth.KindStaff:
		st, err := a.svc.GetStaff(ctx, c.ID)
		if err != nil && !errors.Is(err, service.ErrNotFound) {
			return ctx, err
		}
		if err != nil || !st.Active || st.Role != c.Role || st.SessionVersion != c.Version {
			return ctx, errSessionOver
		}
		sc := service.Scope{} // administrators: every complex
		if st.Role != string(domain.RoleAdmin) {
			sc.Complexes = append([]int64{}, st.ComplexIDs...)
		}
		ctx = context.WithValue(ctx, scopeKey{}, sc)
	case auth.KindResident:
		blocked, err := a.svc.ResidentBlocked(ctx, c.ID)
		if errors.Is(err, service.ErrNotFound) {
			return ctx, errSessionOver
		}
		if err != nil {
			return ctx, err
		}
		if blocked {
			return ctx, errResidentBlocked
		}
	default:
		return ctx, errSessionOver
	}
	return context.WithValue(ctx, ctxKey{}, c), nil
}

func failIdentify(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errSessionOver):
		writeError(w, http.StatusUnauthorized, "unauthorized")
	case errors.Is(err, errResidentBlocked):
		writeError(w, http.StatusForbidden, "blocked")
	default:
		fail(w, r, err)
	}
}

func (a *API) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		ctx, err := a.identify(r.Context(), token)
		if err != nil {
			failIdentify(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// withClientIP takes the address our nginx has seen (it always overwrites the header, a client cannot forge it).
// The address is written to the access journal only: nothing is allowed or forbidden by it.
func withClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := r.Header.Get("X-Real-IP")
		if net.ParseIP(ip) == nil {
			ip, _, _ = net.SplitHostPort(r.RemoteAddr)
		}
		next.ServeHTTP(w, r.WithContext(service.WithIP(r.Context(), ip)))
	})
}

func requireResident(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if claimsFrom(r.Context()).Kind != auth.KindResident {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireStaff(roles ...domain.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := claimsFrom(r.Context())
			if c.Kind != auth.KindStaff {
				writeError(w, http.StatusForbidden, "forbidden")
				return
			}
			for _, role := range roles {
				if domain.Role(c.Role) == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			writeError(w, http.StatusForbidden, "forbidden")
		})
	}
}

func actorFrom(ctx context.Context) service.Actor {
	c := claimsFrom(ctx)
	if c.Kind == auth.KindResident {
		return service.Actor{Role: domain.RoleResident, ID: c.ID}
	}
	return service.Actor{Role: domain.Role(c.Role), ID: c.ID}
}

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return service.ValidationError{Msg: "Некорректный запрос"}
	}
	return nil
}

// fail maps service errors to HTTP responses; unexpected errors are logged and hidden.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var ve service.ValidationError
	switch {
	case errors.As(err, &ve):
		writeError(w, http.StatusBadRequest, ve.Msg)
	case errors.Is(err, service.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden")
	case errors.Is(err, service.ErrConflict):
		writeError(w, http.StatusConflict, "Действие недоступно в текущем статусе")
	case errors.Is(err, service.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "too many attempts")
	default:
		slog.Error("request failed", "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

func idParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, service.ValidationError{Msg: "bad id"}
	}
	return id, nil
}
