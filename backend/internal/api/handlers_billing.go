package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"allinone/backend/internal/billing"
)

func (a *API) residentPayments(w http.ResponseWriter, r *http.Request) {
	out, err := a.svc.ResidentPayments(r.Context(), claimsFrom(r.Context()).ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) adminBillingSummary(w http.ResponseWriter, r *http.Request) {
	journal, err := billing.Journal(r.Context(), a.svc.BillingDB(), false)
	if err != nil {
		fail(w, r, err)
		return
	}
	pending := 0
	for _, j := range journal {
		if j.Exported == nil {
			pending++
		}
	}
	type row struct {
		ID        int64      `json:"id"`
		Kind      string     `json:"kind"`
		Account   *string    `json:"account"`
		Premise   string     `json:"premise"`
		RequestID *int64     `json:"requestId"`
		Amount    int64      `json:"amount"`
		Method    *string    `json:"method"`
		CreatedAt time.Time  `json:"createdAt"`
		Exported  *time.Time `json:"exportedAt"`
	}
	last := []row{}
	for i := len(journal) - 1; i >= 0 && len(last) < 30; i-- {
		j := journal[i]
		last = append(last, row{j.ID, j.Kind, j.Account, j.House + ", " + j.Premise, j.RequestID, j.Amount, j.Method, j.CreatedAt, j.Exported})
	}
	writeJSON(w, http.StatusOK, map[string]any{"pendingJournal": pending, "journal": last})
}

// writeCSV sends a semicolon-separated UTF-8 CSV with BOM, which Excel and 1C open correctly.
func writeCSV(w http.ResponseWriter, name string, header []string, rows [][]string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
	_, _ = w.Write([]byte(string(rune(0xFEFF))))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	_ = cw.Write(header)
	_ = cw.WriteAll(rows)
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// adminExportJournal exports charges and payments not exported yet (all=1: everything) and marks them exported.
func (a *API) adminExportJournal(w http.ResponseWriter, r *http.Request) {
	list, err := billing.Journal(r.Context(), a.svc.BillingDB(), r.URL.Query().Get("all") != "1")
	if err != nil {
		fail(w, r, err)
		return
	}
	loc := a.svc.Config().Location
	rows := make([][]string, 0, len(list))
	ids := make([]int64, 0, len(list))
	for _, j := range list {
		req := ""
		if j.RequestID != nil {
			req = strconv.FormatInt(*j.RequestID, 10)
		}
		rows = append(rows, []string{strconv.FormatInt(j.ID, 10), j.CreatedAt.In(loc).Format("2006-01-02 15:04"), j.Kind,
			str(j.Account), j.House, j.Premise, req, strconv.FormatInt(j.Amount, 10), str(j.IKPU), str(j.Method)})
		ids = append(ids, j.ID)
	}
	if err := billing.MarkExported(r.Context(), a.svc.BillingDB(), "billing_journal", ids); err != nil {
		fail(w, r, err)
		return
	}
	writeCSV(w, "billing_journal.csv", []string{"id", "date", "kind", "account", "house", "premise", "request", "amount_sum", "ikpu", "method"}, rows)
}
