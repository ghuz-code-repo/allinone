package service

import (
	"testing"
	"time"

	"allinone/backend/internal/config"
)

func TestLockedMinutes(t *testing.T) {
	for left, want := range map[time.Duration]int{
		-time.Minute:                    1, // about to open: never "0 minutes"
		30 * time.Second:                1,
		2*time.Minute + 5*time.Second:   3,
		14*time.Minute + 59*time.Second: 15,
	} {
		if got := (LockedError{Until: time.Now().Add(left)}).Minutes(); got != want {
			t.Errorf("%v left: %d minutes, want %d", left, got, want)
		}
	}
}

func TestCodeHash(t *testing.T) {
	s := &Service{cfg: config.Config{TokenSecret: "a"}}
	other := &Service{cfg: config.Config{TokenSecret: "b"}}
	h := s.codeHash("login-1", "012345")
	if h != s.codeHash("login-1", "012345") {
		t.Fatal("the same code must give the same hash")
	}
	if h == s.codeHash("login-2", "012345") || h == s.codeHash("login-1", "012346") || h == other.codeHash("login-1", "012345") {
		t.Fatal("the hash must depend on the login attempt, the code and the server secret")
	}
}

func TestAccessKindsHaveGroups(t *testing.T) {
	groups := map[string]bool{"logins": true, "failures": true, "staff": true, "residents": true}
	for k, v := range accessKinds {
		if v.title == "" || !groups[v.group] {
			t.Errorf("%s: title %q, group %q", k, v.title, v.group)
		}
	}
}
