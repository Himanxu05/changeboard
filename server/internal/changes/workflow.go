package changes

import (
	"slices"
	"strings"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/users"
)

// Status represents a stage in the change-request lifecycle.
type Status string

const (
	StatusDraft      Status = "draft"
	StatusSubmitted  Status = "submitted"
	StatusApproved   Status = "approved"
	StatusRejected   Status = "rejected"
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
	StatusFailed     Status = "failed"
	StatusRolledBack Status = "rolled_back"
	StatusCancelled  Status = "cancelled"
)

// Statuses lists all valid lifecycle statuses.
var Statuses = []Status{
	StatusDraft, StatusSubmitted, StatusApproved, StatusRejected,
	StatusInProgress, StatusCompleted, StatusFailed, StatusRolledBack, StatusCancelled,
}

// Action represents a workflow transition request.
type Action string

const (
	ActionSubmit   Action = "submit"
	ActionApprove  Action = "approve"
	ActionReject   Action = "reject"
	ActionRevise   Action = "revise"
	ActionStart    Action = "start"
	ActionComplete Action = "complete"
	ActionFail     Action = "fail"
	ActionRollback Action = "rollback"
	ActionCancel   Action = "cancel"
)

// Actions lists all valid lifecycle actions.
var Actions = []Action{
	ActionSubmit, ActionApprove, ActionReject, ActionRevise,
	ActionStart, ActionComplete, ActionFail, ActionRollback, ActionCancel,
}

// Risk classifies change impact.
type Risk string

const (
	RiskLow    Risk = "low"
	RiskMedium Risk = "medium"
	RiskHigh   Risk = "high"
)

// Risks lists all valid risk levels.
var Risks = []Risk{RiskLow, RiskMedium, RiskHigh}

// ChangeState holds the pure workflow inputs decoupled from MongoDB.
type ChangeState struct {
	Status      Status
	OwnerID     string
	Risk        Risk
	ApproverIDs []string
	WindowStart time.Time
	WindowEnd   time.Time
}

// Actor identifies the user attempting a workflow action.
type Actor struct {
	ID   string
	Role users.Role
}

// Decision is the result of evaluating a transition rule.
type Decision struct {
	OK     bool
	Next   Status
	Code   int
	Reason string
}

var allowedFrom = map[Action][]Status{
	ActionSubmit:   {StatusDraft},
	ActionApprove:  {StatusSubmitted},
	ActionReject:   {StatusSubmitted},
	ActionRevise:   {StatusRejected},
	ActionStart:    {StatusApproved},
	ActionComplete: {StatusInProgress},
	ActionFail:     {StatusInProgress},
	ActionRollback: {StatusFailed},
	ActionCancel:   {StatusDraft, StatusSubmitted, StatusApproved},
}

// RequiredApprovals returns 2 for high-risk changes and 1 otherwise.
func RequiredApprovals(risk Risk) int {
	if risk == RiskHigh {
		return 2
	}
	return 1
}

func deny(code int, reason string) Decision {
	return Decision{OK: false, Code: code, Reason: reason}
}

// Decide evaluates whether actor may apply action to change at time now.
func Decide(change ChangeState, actor Actor, action Action, now time.Time, comment string) Decision {
	if !slices.Contains(allowedFrom[action], change.Status) {
		return deny(409, "Cannot "+string(action)+" a change that is "+string(change.Status))
	}
	isOwner := actor.ID == change.OwnerID
	isAdmin := actor.Role == users.RoleAdmin

	switch action {
	case ActionSubmit, ActionRevise:
		if !isOwner {
			return deny(403, "Only the requester can "+string(action)+" this change")
		}
		next := StatusSubmitted
		if action == ActionRevise {
			next = StatusDraft
		}
		return Decision{OK: true, Next: next}

	case ActionApprove, ActionReject:
		if actor.Role != users.RoleApprover && !isAdmin {
			return deny(403, "Only approvers can review changes")
		}
		// Separation of duties: nobody reviews their own change, admins included.
		if isOwner {
			return deny(403, "You cannot review your own change")
		}
		if slices.Contains(change.ApproverIDs, actor.ID) {
			return deny(409, "You already approved this change")
		}
		if action == ActionReject {
			if strings.TrimSpace(comment) == "" {
				return deny(422, "A rejection needs a comment")
			}
			return Decision{OK: true, Next: StatusRejected}
		}
		if len(change.ApproverIDs)+1 >= RequiredApprovals(change.Risk) {
			return Decision{OK: true, Next: StatusApproved}
		}
		return Decision{OK: true, Next: StatusSubmitted}

	case ActionStart:
		if !isOwner && !isAdmin {
			return deny(403, "Only the requester or an admin can start this change")
		}
		if now.Before(change.WindowStart) || now.After(change.WindowEnd) {
			return deny(422, "Changes can only start inside their approved change window")
		}
		return Decision{OK: true, Next: StatusInProgress}

	case ActionComplete, ActionFail, ActionRollback, ActionCancel:
		if !isOwner && !isAdmin {
			return deny(403, "Only the requester or an admin can "+string(action)+" this change")
		}
		if action == ActionFail && strings.TrimSpace(comment) == "" {
			return deny(422, "Describe what went wrong")
		}
		switch action {
		case ActionComplete:
			return Decision{OK: true, Next: StatusCompleted}
		case ActionFail:
			return Decision{OK: true, Next: StatusFailed}
		case ActionRollback:
			return Decision{OK: true, Next: StatusRolledBack}
		default:
			return Decision{OK: true, Next: StatusCancelled}
		}
	}
	return deny(400, "Unknown action")
}

// AllowedActions returns the actions the UI should offer actor for change at time now.
func AllowedActions(change ChangeState, actor Actor, now time.Time) []Action {
	out := make([]Action, 0)
	for _, a := range Actions {
		if Decide(change, actor, a, now, "comment").OK {
			out = append(out, a)
		}
	}
	return out
}

// IsValidStatus checks whether s is a supported status.
func IsValidStatus(s string) bool { return slices.Contains(Statuses, Status(s)) }

// IsValidAction checks whether a is a supported action.
func IsValidAction(a string) bool { return slices.Contains(Actions, Action(a)) }

// IsValidRisk checks whether r is a supported risk level.
func IsValidRisk(r string) bool { return slices.Contains(Risks, Risk(r)) }
