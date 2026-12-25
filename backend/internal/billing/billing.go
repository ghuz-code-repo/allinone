// Package billing is the contract between the CRM and the management company's accounting system (for example 1C).
//
// The CRM core talks only to Adapter. The MVP ships Stub:
//   - personal accounts, owners and the control question are served by the CRM registry (imported from CSV);
//   - balances and accruals are unavailable;
//   - charges for paid services and received payments are written to a journal
//     and exported as CSV for import into the accounting system.
//
// A real adapter (1C, payment providers) replaces Stub without changes in the rest of the code.
package billing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrUnavailable means the accounting system is not connected: the UI shows "data unavailable".
var ErrUnavailable = errors.New("billing data unavailable")

type Balance struct {
	Debt      int64     `json:"debt"` // sum; negative = prepayment
	UpdatedAt time.Time `json:"updatedAt"`
}

type Charge struct {
	Period string `json:"period"` // YYYY-MM
	Amount int64  `json:"amount"`
	Title  string `json:"title"`
}

type ChargeInput struct {
	PremiseID int64
	RequestID int64
	Amount    int64
	IKPU      *string
}

type PaymentInput struct {
	PremiseID int64
	RequestID int64
	Amount    int64
	Method    string
}

type Adapter interface {
	// Balance of maintenance fees for the premise.
	Balance(ctx context.Context, premiseID int64) (Balance, error)
	// Charges: accruals for the "My payments" screen.
	Charges(ctx context.Context, premiseID int64) ([]Charge, error)
	// AddCharge books a one-off charge (paid service) to the premise's personal account.
	AddCharge(ctx context.Context, c ChargeInput) error
	// RegisterPayment reports a payment received for a paid request.
	RegisterPayment(ctx context.Context, p PaymentInput) error
}

// Stub journals outgoing operations in the CRM database; financial data is unavailable.
type Stub struct{ DB *pgxpool.Pool }

func (Stub) Balance(context.Context, int64) (Balance, error) { return Balance{}, ErrUnavailable }

func (Stub) Charges(context.Context, int64) ([]Charge, error) { return nil, ErrUnavailable }

func (s Stub) AddCharge(ctx context.Context, c ChargeInput) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO billing_journal (kind, premise_id, request_id, amount, ikpu) VALUES ('charge', $1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, c.PremiseID, c.RequestID, c.Amount, c.IKPU)
	return err
}

func (s Stub) RegisterPayment(ctx context.Context, p PaymentInput) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO billing_journal (kind, premise_id, request_id, amount, method) VALUES ('payment', $1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, p.PremiseID, p.RequestID, p.Amount, p.Method)
	return err
}

var _ Adapter = Stub{}

// ---------- CSV export for the accounting system ----------

type JournalRow struct {
	ID        int64      `db:"id"`
	Kind      string     `db:"kind"`
	Account   *string    `db:"account"` // the premise's UK personal account
	House     string     `db:"house"`
	Premise   string     `db:"premise"`
	RequestID *int64     `db:"request_id"`
	Amount    int64      `db:"amount"`
	IKPU      *string    `db:"ikpu"`
	Method    *string    `db:"method"`
	CreatedAt time.Time  `db:"created_at"`
	Exported  *time.Time `db:"exported_at"`
}

// Journal returns journal rows (only not yet exported ones when pending is true).
func Journal(ctx context.Context, db *pgxpool.Pool, pending bool) ([]JournalRow, error) {
	rows, _ := db.Query(ctx, `
		SELECT j.id, j.kind, (SELECT a.value FROM account_ids a WHERE a.premise_id = j.premise_id AND a.kind = 'uk' LIMIT 1) AS account,
		       h.name AS house, p.number AS premise, j.request_id, j.amount, j.ikpu, j.method, j.created_at, j.exported_at
		FROM billing_journal j JOIN premises p ON p.id = j.premise_id JOIN houses h ON h.id = p.house_id
		WHERE NOT $1 OR j.exported_at IS NULL ORDER BY j.id`, pending)
	return pgx.CollectRows(rows, pgx.RowToStructByName[JournalRow])
}

// MarkExported flags exported rows so the next export contains only new ones.
func MarkExported(ctx context.Context, db *pgxpool.Pool, table string, ids []int64) error {
	if table != "billing_journal" {
		return errors.New("unknown table")
	}
	_, err := db.Exec(ctx, `UPDATE `+table+` SET exported_at = now() WHERE id = ANY($1) AND exported_at IS NULL`, ids)
	return err
}
