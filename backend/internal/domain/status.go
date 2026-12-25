// Package domain holds business rules that do not depend on storage or transport.
package domain

import (
	"errors"
	"slices"
)

type Status string

const (
	StatusNew            Status = "new"
	StatusAssigned       Status = "assigned"
	StatusInProgress     Status = "in_progress"
	StatusPaused         Status = "paused"
	StatusResidentReview Status = "resident_review" // the worker reported, waiting for resident acceptance
	StatusReturned       Status = "returned"        // resident reported remarks, back to dispatcher
	StatusClosed         Status = "closed"
	StatusCancelled      Status = "cancelled"
)

// Open statuses are those where SLA is still running.
func (s Status) Open() bool {
	return s != StatusClosed && s != StatusCancelled
}

type Role string

const (
	RoleResident   Role = "resident"
	RoleWorker     Role = "worker"
	RoleDispatcher Role = "dispatcher"
	RoleAdmin      Role = "admin"
	RoleSystem     Role = "system"
)

type Action string

const (
	ActAssign         Action = "assign"   // dispatcher assigns or reassigns a worker, also when the work has started
	ActAccept         Action = "accept"   // worker confirms the assignment
	ActDecline        Action = "decline"  // worker refuses, request returns to the queue
	ActEnRoute        Action = "en_route" // worker left for the address
	ActOnSite         Action = "on_site"
	ActStartWork      Action = "start_work"
	ActPause          Action = "pause"
	ActResume         Action = "resume"
	ActReport         Action = "report" // worker submitted the report: the resident gets it for acceptance
	ActRework         Action = "rework" // dispatcher sends back to the worker (the resident said by phone it is not done)
	ActResidentAccept Action = "resident_accept"
	ActResidentReject Action = "resident_reject"
	ActAutoClose      Action = "auto_close"
	ActCancel         Action = "cancel"
	// ActClose: the dispatcher closes a finished request after confirming with the resident by phone
	// (requests taken by phone have no resident in Telegram to accept them).
	ActClose Action = "close"
)

// Work stages: "accepted" inside StatusAssigned, the others inside StatusInProgress.
const (
	StageAccepted = "accepted"
	StageEnRoute  = "en_route"
	StageOnSite   = "on_site"
	StageWorking  = "working"
)

type rule struct {
	from  []Status
	to    Status // empty: status does not change
	roles []Role
}

var staffRoles = []Role{RoleDispatcher, RoleAdmin}

var rules = map[Action]rule{
	ActAssign:         {from: []Status{StatusNew, StatusAssigned, StatusReturned, StatusInProgress, StatusPaused}, to: StatusAssigned, roles: []Role{RoleDispatcher, RoleAdmin, RoleSystem}}, // system = the planner
	ActAccept:         {from: []Status{StatusAssigned}, roles: []Role{RoleWorker}},
	ActDecline:        {from: []Status{StatusAssigned}, to: StatusNew, roles: []Role{RoleWorker}},
	ActEnRoute:        {from: []Status{StatusAssigned}, to: StatusInProgress, roles: []Role{RoleWorker}},
	ActOnSite:         {from: []Status{StatusAssigned, StatusInProgress}, to: StatusInProgress, roles: []Role{RoleWorker}},
	ActStartWork:      {from: []Status{StatusAssigned, StatusInProgress}, to: StatusInProgress, roles: []Role{RoleWorker}},
	ActPause:          {from: []Status{StatusInProgress}, to: StatusPaused, roles: []Role{RoleWorker}},
	ActResume:         {from: []Status{StatusPaused}, to: StatusInProgress, roles: []Role{RoleWorker}},
	ActReport:         {from: []Status{StatusInProgress}, to: StatusResidentReview, roles: []Role{RoleWorker}},
	ActRework:         {from: []Status{StatusResidentReview}, to: StatusInProgress, roles: staffRoles},
	ActResidentAccept: {from: []Status{StatusResidentReview}, to: StatusClosed, roles: []Role{RoleResident}},
	ActResidentReject: {from: []Status{StatusResidentReview}, to: StatusReturned, roles: []Role{RoleResident}},
	ActAutoClose:      {from: []Status{StatusResidentReview}, to: StatusClosed, roles: []Role{RoleSystem}},
	ActClose:          {from: []Status{StatusResidentReview}, to: StatusClosed, roles: staffRoles},
	ActCancel: {from: []Status{StatusNew, StatusAssigned, StatusInProgress, StatusPaused, StatusReturned},
		to: StatusCancelled, roles: []Role{RoleResident, RoleDispatcher, RoleAdmin}},
}

var (
	ErrUnknownAction = errors.New("unknown action")
	ErrForbidden     = errors.New("action not allowed for this role")
	ErrBadTransition = errors.New("action not allowed in current status")
)

// Next returns the status after applying action, or an error if the transition is not allowed.
// A resident may cancel only before work has started.
func Next(current Status, action Action, role Role) (Status, error) {
	r, ok := rules[action]
	if !ok {
		return "", ErrUnknownAction
	}
	if !slices.Contains(r.roles, role) {
		return "", ErrForbidden
	}
	if !slices.Contains(r.from, current) {
		return "", ErrBadTransition
	}
	if action == ActCancel && role == RoleResident && current != StatusNew && current != StatusAssigned {
		return "", ErrBadTransition
	}
	if r.to == "" {
		return current, nil
	}
	return r.to, nil
}

// WorkerActions lists the buttons shown to a worker: only the next sensible steps for the status and work stage
// (the rules above still accept the other allowed actions).
func WorkerActions(s Status, stage string) []Action {
	switch s {
	case StatusAssigned:
		if stage == StageAccepted {
			return []Action{ActEnRoute, ActOnSite, ActStartWork, ActDecline}
		}
		return []Action{ActAccept, ActDecline}
	case StatusInProgress:
		switch stage {
		case StageEnRoute:
			return []Action{ActOnSite, ActStartWork, ActPause}
		case StageOnSite:
			return []Action{ActStartWork, ActPause, ActReport}
		case StageWorking:
			return []Action{ActPause, ActReport}
		}
		return []Action{ActOnSite, ActStartWork, ActPause, ActReport}
	case StatusPaused:
		return []Action{ActResume}
	}
	return []Action{} // JSON [] rather than null
}
