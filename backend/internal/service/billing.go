package service

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"allinone/backend/internal/billing"
)

// SetBilling replaces the billing adapter (the stub by default).
func (s *Service) SetBilling(b billing.Adapter) { s.billing = b }

// recordCharge books the accepted paid request to the personal account through the billing adapter.
func (s *Service) recordCharge(ctx context.Context, requestID int64) {
	var premise int64
	var amount *int64
	var ikpu *string
	err := s.db.QueryRow(ctx, `SELECT r.premise_id, r.final_price, sv.ikpu FROM requests r LEFT JOIN services sv ON sv.id = r.service_id
		WHERE r.id = $1 AND r.paid AND r.payment_status = 'pending'`, requestID).Scan(&premise, &amount, &ikpu)
	if errors.Is(err, pgx.ErrNoRows) || amount == nil {
		return
	}
	if err == nil {
		err = s.billing.AddCharge(ctx, billing.ChargeInput{PremiseID: premise, RequestID: requestID, Amount: *amount, IKPU: ikpu})
	}
	if err != nil {
		slog.Warn("billing charge", "request", requestID, "err", err)
	}
}

func (s *Service) recordPayment(ctx context.Context, requestID int64, method string) {
	var premise int64
	var amount *int64
	err := s.db.QueryRow(ctx, `SELECT premise_id, final_price FROM requests WHERE id = $1`, requestID).Scan(&premise, &amount)
	if err == nil && amount != nil {
		err = s.billing.RegisterPayment(ctx, billing.PaymentInput{PremiseID: premise, RequestID: requestID, Amount: *amount, Method: method})
	}
	if err != nil {
		slog.Warn("billing payment", "request", requestID, "err", err)
	}
}

type PremiseBalance struct {
	PremiseID int64            `json:"premiseId"`
	Balance   *billing.Balance `json:"balance"` // nil: accounting system not connected
}

type ResidentPayments struct {
	Balances []PremiseBalance `json:"balances"`
	Requests []Request        `json:"requests"` // paid services of the resident
}

func (s *Service) ResidentPayments(ctx context.Context, residentID int64) (ResidentPayments, error) {
	out := ResidentPayments{Balances: []PremiseBalance{}, Requests: []Request{}}
	rows, _ := s.db.Query(ctx, `SELECT premise_id FROM resident_premises WHERE tg_user_id = $1 AND verified AND role <> 'tenant' ORDER BY premise_id`, residentID)
	premises, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return out, err
	}
	for _, p := range premises {
		pb := PremiseBalance{PremiseID: p}
		b, err := s.billing.Balance(ctx, p)
		switch {
		case err == nil:
			pb.Balance = &b
		case !errors.Is(err, billing.ErrUnavailable):
			return out, err
		}
		out.Balances = append(out.Balances, pb)
	}
	all, err := s.ListRequests(ctx, ListFilter{ResidentID: residentID})
	if err != nil {
		return out, err
	}
	for _, r := range all {
		if r.Paid && r.TgUserID != nil && *r.TgUserID == residentID {
			out.Requests = append(out.Requests, r)
		}
	}
	return out, nil
}

// BillingDB gives the export handlers access to the journal (the stub keeps it in the CRM database).
func (s *Service) BillingDB() *pgxpool.Pool { return s.db }
