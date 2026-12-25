package service

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"allinone/backend/internal/config"
)

func TestFormatSum(t *testing.T) {
	cases := map[int64]string{0: "0 сум", 999: "999 сум", 1000: "1 000 сум", 150000: "150 000 сум", 1234567: "1 234 567 сум"}
	for in, want := range cases {
		if got := FormatSum(in, "ru"); got != want {
			t.Errorf("FormatSum(%d) = %q, want %q", in, got, want)
		}
	}
	if got := FormatSum(60000, "uz"); got != "60 000 so‘m" {
		t.Errorf("uz: %q", got)
	}
}

func TestPaymentLinks(t *testing.T) {
	price := int64(150000)
	r := Request{ID: 42, PaymentStatus: "pending", FinalPrice: &price}

	s := &Service{cfg: config.Config{WebAppURL: "https://crm.example.uz"}}
	if links := s.PaymentLinks(r); len(links) != 0 {
		t.Fatalf("no merchants configured, got %v", links)
	}

	s.cfg.PaymeMerchantID, s.cfg.PaymeAccountField = "m123", "order_id"
	s.cfg.ClickServiceID, s.cfg.ClickMerchantID = "77", "88"
	links := s.PaymentLinks(r)
	if len(links) != 2 {
		t.Fatalf("want payme and click, got %v", links)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(links[0].URL, "https://checkout.paycom.uz/"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "m=m123;ac.order_id=42;a=15000000;c=https://crm.example.uz/app?r=42"; string(raw) != want {
		t.Errorf("payme params %q, want %q", raw, want)
	}
	if !strings.Contains(links[1].URL, "amount=150000") || !strings.Contains(links[1].URL, "transaction_param=42") {
		t.Errorf("click url %q", links[1].URL)
	}

	r.PaymentStatus = "paid"
	if len(s.PaymentLinks(r)) != 0 {
		t.Error("paid request must have no payment links")
	}
}

func TestFullDate(t *testing.T) {
	d := time.Date(2027, 1, 1, 17, 21, 0, 0, time.UTC)
	if got := fullDate(d, "ru"); got != "1 января 2027, 17:21" {
		t.Fatal(got)
	}
	if got := fullDate(d, "uz"); got != "1-yanvar 2027, 17:21" {
		t.Fatal(got)
	}
}
