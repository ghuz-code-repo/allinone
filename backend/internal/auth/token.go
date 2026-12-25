// Package auth issues session tokens and validates Telegram Mini App init data.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Kind distinguishes resident (Telegram) sessions from staff (login/password) sessions.
type Kind string

const (
	KindResident Kind = "res"
	KindStaff    Kind = "staff"
)

type Claims struct {
	Kind Kind   `json:"k"`
	ID   int64  `json:"id"`
	Role string `json:"r,omitempty"`
	// Version is the session version of a staff member: raising it in the database ends the sessions issued before.
	Version int   `json:"v,omitempty"`
	Exp     int64 `json:"exp"`
}

var ErrInvalidToken = errors.New("invalid token")

type Signer struct {
	secret []byte
	ttl    time.Duration
}

func NewSigner(secret string, ttl time.Duration) *Signer {
	return &Signer{secret: []byte(secret), ttl: ttl}
}

// Issue signs a session for the default time.
func (s *Signer) Issue(kind Kind, id int64, role string) (string, error) {
	return s.issue(Claims{Kind: kind, ID: id, Role: role}, s.ttl)
}

// IssueStaff signs a staff session tied to the person's session version.
func (s *Signer) IssueStaff(id int64, role string, version int, ttl time.Duration) (string, error) {
	return s.issue(Claims{Kind: KindStaff, ID: id, Role: role, Version: version}, ttl)
}

func (s *Signer) issue(c Claims, ttl time.Duration) (string, error) {
	c.Exp = time.Now().Add(ttl).Unix()
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	return p + "." + base64.RawURLEncoding.EncodeToString(s.sign(p)), nil
}

func (s *Signer) Parse(token string) (Claims, error) {
	p, sig, ok := strings.Cut(token, ".")
	if !ok {
		return Claims{}, ErrInvalidToken
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, s.sign(p)) {
		return Claims{}, ErrInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var c Claims
	if err := json.Unmarshal(raw, &c); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if time.Now().Unix() > c.Exp {
		return Claims{}, ErrInvalidToken
	}
	return c, nil
}

func (s *Signer) sign(p string) []byte {
	m := hmac.New(sha256.New, s.secret)
	m.Write([]byte(p))
	return m.Sum(nil)
}
