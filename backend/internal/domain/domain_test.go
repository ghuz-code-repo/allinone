package domain

import (
	"slices"
	"testing"
)

func TestNext(t *testing.T) {
	cases := []struct {
		name    string
		from    Status
		action  Action
		role    Role
		want    Status
		wantErr error
	}{
		{"dispatcher assigns new", StatusNew, ActAssign, RoleDispatcher, StatusAssigned, nil},
		{"worker cannot assign", StatusNew, ActAssign, RoleWorker, "", ErrForbidden},
		{"worker accept keeps status", StatusAssigned, ActAccept, RoleWorker, StatusAssigned, nil},
		{"worker declines", StatusAssigned, ActDecline, RoleWorker, StatusNew, nil},
		{"worker en route", StatusAssigned, ActEnRoute, RoleWorker, StatusInProgress, nil},
		{"report goes to the resident", StatusInProgress, ActReport, RoleWorker, StatusResidentReview, nil},
		{"report from paused fails", StatusPaused, ActReport, RoleWorker, "", ErrBadTransition},
		{"dispatcher rework after a call", StatusResidentReview, ActRework, RoleAdmin, StatusInProgress, nil},
		{"worker cannot rework", StatusResidentReview, ActRework, RoleWorker, "", ErrForbidden},
		{"dispatcher closes after a call", StatusResidentReview, ActClose, RoleDispatcher, StatusClosed, nil},
		{"approve is gone", StatusResidentReview, Action("approve"), RoleDispatcher, "", ErrUnknownAction},
		{"resident cannot cancel accepted work", StatusResidentReview, ActCancel, RoleResident, "", ErrBadTransition},
		{"resident accepts", StatusResidentReview, ActResidentAccept, RoleResident, StatusClosed, nil},
		{"resident rejects", StatusResidentReview, ActResidentReject, RoleResident, StatusReturned, nil},
		{"system auto close", StatusResidentReview, ActAutoClose, RoleSystem, StatusClosed, nil},
		{"planner assigns new", StatusNew, ActAssign, RoleSystem, StatusAssigned, nil},
		{"reassign returned", StatusReturned, ActAssign, RoleDispatcher, StatusAssigned, nil},
		{"hand over started work", StatusInProgress, ActAssign, RoleDispatcher, StatusAssigned, nil},
		{"hand over paused work", StatusPaused, ActAssign, RoleAdmin, StatusAssigned, nil},
		{"worker cannot hand over", StatusInProgress, ActAssign, RoleWorker, "", ErrForbidden},
		{"no hand over at resident review", StatusResidentReview, ActAssign, RoleDispatcher, "", ErrBadTransition},
		{"resident cancels new", StatusNew, ActCancel, RoleResident, StatusCancelled, nil},
		{"resident cannot cancel in progress", StatusInProgress, ActCancel, RoleResident, "", ErrBadTransition},
		{"dispatcher cancels in progress", StatusInProgress, ActCancel, RoleDispatcher, StatusCancelled, nil},
		{"closed cannot be cancelled", StatusClosed, ActCancel, RoleDispatcher, "", ErrBadTransition},
		{"unknown action", StatusNew, Action("x"), RoleAdmin, "", ErrUnknownAction},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Next(c.from, c.action, c.role)
			if err != c.wantErr {
				t.Fatalf("err = %v, want %v", err, c.wantErr)
			}
			if got != c.want {
				t.Fatalf("status = %q, want %q", got, c.want)
			}
		})
	}
}

func TestNormalizeAccount(t *testing.T) {
	cases := map[string]string{
		"UK-100001":   "UK100001",
		" uk 100 001": "UK100001",
		"000123":      "123",
		"00-01-23":    "123",
		"0000":        "0",
		"GAZ/00045":   "GAZ00045",
		"":            "",
	}
	for in, want := range cases {
		if got := NormalizeAccount(in); got != want {
			t.Errorf("NormalizeAccount(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"+998 90 123-45-67": "998901234567",
		"901234567":         "998901234567",
		"998901234567":      "998901234567",
		"12345":             "",
	}
	for in, want := range cases {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWorkerActions(t *testing.T) {
	cases := []struct {
		status Status
		stage  string
		want   []Action
	}{
		{StatusAssigned, "", []Action{ActAccept, ActDecline}},
		{StatusAssigned, StageAccepted, []Action{ActEnRoute, ActOnSite, ActStartWork, ActDecline}},
		{StatusInProgress, StageEnRoute, []Action{ActOnSite, ActStartWork, ActPause}},
		{StatusInProgress, StageOnSite, []Action{ActStartWork, ActPause, ActReport}},
		{StatusInProgress, StageWorking, []Action{ActPause, ActReport}},
		{StatusPaused, StageWorking, []Action{ActResume}},
		{StatusResidentReview, "", []Action{}},
	}
	for _, c := range cases {
		if got := WorkerActions(c.status, c.stage); !slices.Equal(got, c.want) {
			t.Errorf("WorkerActions(%s, %q) = %v, want %v", c.status, c.stage, got, c.want)
		}
	}
}
