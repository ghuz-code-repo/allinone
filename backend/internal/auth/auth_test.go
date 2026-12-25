package auth

import (
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signInitData(botToken string, fields map[string]string) string {
	pairs := make([]string, 0, len(fields))
	for k, v := range fields {
		pairs = append(pairs, k+"="+v)
	}
	sort.Strings(pairs)
	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	hash := hex.EncodeToString(hmacSHA256(secret, []byte(strings.Join(pairs, "\n"))))
	q := url.Values{}
	for k, v := range fields {
		q.Set(k, v)
	}
	q.Set("hash", hash)
	return q.Encode()
}

func TestValidateInitData(t *testing.T) {
	const token = "123456:TEST"
	now := time.Unix(1_800_000_000, 0)
	fields := map[string]string{
		"auth_date": strconv.FormatInt(now.Add(-5*time.Minute).Unix(), 10),
		"query_id":  "AAH",
		"user":      `{"id":42,"first_name":"Ali","language_code":"uz"}`,
	}
	data := signInitData(token, fields)

	u, err := ValidateInitData(data, token, time.Hour, now)
	if err != nil {
		t.Fatalf("valid data rejected: %v", err)
	}
	if u.ID != 42 || u.FirstName != "Ali" {
		t.Fatalf("unexpected user %+v", u)
	}

	if _, err := ValidateInitData(data, "other:TOKEN", time.Hour, now); err != ErrInitDataInvalid {
		t.Fatalf("wrong token: got %v", err)
	}
	if _, err := ValidateInitData(data, token, time.Minute, now); err != ErrInitDataExpired {
		t.Fatalf("expired: got %v", err)
	}
	tampered := strings.Replace(data, "Ali", "Bob", 1)
	if _, err := ValidateInitData(tampered, token, time.Hour, now); err != ErrInitDataInvalid {
		t.Fatalf("tampered: got %v", err)
	}
}

func TestSigner(t *testing.T) {
	s := NewSigner("secret", time.Hour)
	tok, err := s.Issue(KindStaff, 7, "dispatcher")
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Parse(tok)
	if err != nil || c.ID != 7 || c.Kind != KindStaff || c.Role != "dispatcher" {
		t.Fatalf("parse: %+v %v", c, err)
	}
	if _, err := NewSigner("other", time.Hour).Parse(tok); err != ErrInvalidToken {
		t.Fatalf("foreign secret accepted: %v", err)
	}
	if _, err := NewSigner("secret", -time.Hour).Parse(mustIssue(t, NewSigner("secret", -time.Hour))); err != ErrInvalidToken {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestStaffSessionVersion(t *testing.T) {
	s := NewSigner("secret", time.Hour)
	tok, err := s.IssueStaff(7, "admin", 3, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Parse(tok)
	if err != nil || c.Kind != KindStaff || c.Version != 3 || c.Role != "admin" {
		t.Fatalf("parse: %+v %v", c, err)
	}
	if left := time.Until(time.Unix(c.Exp, 0)); left > time.Minute {
		t.Fatalf("the session must live a minute, not %v", left)
	}
	old, _ := s.Issue(KindStaff, 7, "admin") // sessions issued before versions existed
	if c, _ := s.Parse(old); c.Version != 0 {
		t.Fatalf("old session got version %d", c.Version)
	}
}

func mustIssue(t *testing.T, s *Signer) string {
	tok, err := s.Issue(KindResident, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}
