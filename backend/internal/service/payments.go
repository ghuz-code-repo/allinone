package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"

	"allinone/backend/internal/i18n"
)

// PaymentLink is a checkout page of a payment provider for a paid request.
type PaymentLink struct {
	Provider string `json:"provider"` // payme | click
	URL      string `json:"url"`
}

// PaymentLinks builds checkout links for a request awaiting payment. The provider confirms the payment
// through its merchant API (phase 2); until then the dispatcher marks the payment manually.
func (s *Service) PaymentLinks(r Request) []PaymentLink {
	links := []PaymentLink{}
	if r.PaymentStatus != "pending" || r.FinalPrice == nil || *r.FinalPrice <= 0 {
		return links
	}
	amount := *r.FinalPrice
	back := fmt.Sprintf("%s/app?r=%d", s.cfg.WebAppURL, r.ID)
	if s.cfg.PaymeMerchantID != "" {
		// Payme checkout: base64 of "m=<merchant>;ac.<field>=<order>;a=<amount in tiyin>;c=<return url>"
		params := fmt.Sprintf("m=%s;ac.%s=%d;a=%d;c=%s", s.cfg.PaymeMerchantID, s.cfg.PaymeAccountField, r.ID, amount*100, back)
		links = append(links, PaymentLink{Provider: "payme", URL: "https://checkout.paycom.uz/" + base64.StdEncoding.EncodeToString([]byte(params))})
	}
	if s.cfg.ClickServiceID != "" && s.cfg.ClickMerchantID != "" {
		q := url.Values{
			"service_id":        {s.cfg.ClickServiceID},
			"merchant_id":       {s.cfg.ClickMerchantID},
			"amount":            {fmt.Sprint(amount)},
			"transaction_param": {fmt.Sprint(r.ID)},
			"return_url":        {back},
		}
		links = append(links, PaymentLink{Provider: "click", URL: "https://my.click.uz/services/pay?" + q.Encode()})
	}
	return links
}

var paymentMethods = map[string]bool{"cash": true, "click": true, "payme": true, "uzum": true, "transfer": true}

// MarkPaid records the payment of a paid request (by the dispatcher, after checking the payment).
func (s *Service) MarkPaid(ctx context.Context, id int64, actor Actor, method string) error {
	if !paymentMethods[method] {
		return invalid("Укажите способ оплаты")
	}
	tag, err := s.db.Exec(ctx, `UPDATE requests SET payment_status = 'paid', payment_method = $2, paid_at = now(), updated_at = now()
		WHERE id = $1 AND payment_status = 'pending'`, id, method)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	if err := s.addEvent(ctx, s.db, id, actor, "payment", "", "", method); err != nil {
		return err
	}
	s.recordPayment(ctx, id, method)
	go s.notifyPaid(context.WithoutCancel(ctx), id)
	return nil
}

func (s *Service) notifyPaid(ctx context.Context, id int64) {
	r, err := s.GetRequest(ctx, id)
	if err != nil {
		return
	}
	lang := residentLang(r)
	s.send(ctx, r.ResidentTelegramID, i18n.T(lang, "payment_received", r.ID), nil)
}
