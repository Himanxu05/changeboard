package changes

import (
	"reflect"
	"testing"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/users"
)

func baseState() ChangeState {
	return ChangeState{
		Status:      StatusDraft,
		OwnerID:     "dev",
		Risk:        RiskLow,
		ApproverIDs: []string{},
		WindowStart: time.Date(2026, 10, 14, 10, 0, 0, 0, time.UTC),
		WindowEnd:   time.Date(2026, 10, 14, 14, 0, 0, 0, time.UTC),
	}
}

var (
	wfNow    = time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	wfDev    = Actor{ID: "dev", Role: users.RoleRequester}
	wfAppr1  = Actor{ID: "a1", Role: users.RoleApprover}
	wfAppr2  = Actor{ID: "a2", Role: users.RoleApprover}
	wfAdmin  = Actor{ID: "root", Role: users.RoleAdmin}
)

func TestDecideOwnerSubmitsDraft(t *testing.T) {
	got := Decide(baseState(), wfDev, ActionSubmit, wfNow, "")
	if !got.OK || got.Next != StatusSubmitted {
		t.Fatalf("unexpected decision: %+v", got)
	}
}

func TestDecideRejectsInvalidStateWith409(t *testing.T) {
	if d := Decide(baseState(), wfAppr1, ActionApprove, wfNow, ""); d.OK || d.Code != 409 {
		t.Fatalf("expected 409, got %+v", d)
	}
	s := baseState()
	s.Status = StatusCompleted
	if d := Decide(s, wfDev, ActionCancel, wfNow, ""); d.OK || d.Code != 409 {
		t.Fatalf("expected 409, got %+v", d)
	}
}

func TestDecideRequesterCannotApprove(t *testing.T) {
	s := baseState()
	s.Status = StatusSubmitted
	if d := Decide(s, Actor{ID: "other", Role: users.RoleRequester}, ActionApprove, wfNow, ""); d.OK || d.Code != 403 {
		t.Fatalf("expected 403, got %+v", d)
	}
}

func TestDecideSeparationOfDutiesForAdmins(t *testing.T) {
	s := baseState()
	s.Status = StatusSubmitted
	s.OwnerID = "root"
	if d := Decide(s, wfAdmin, ActionApprove, wfNow, ""); d.OK || d.Code != 403 {
		t.Fatalf("expected 403, got %+v", d)
	}
}

func TestDecideLowRiskSingleApproval(t *testing.T) {
	s := baseState()
	s.Status = StatusSubmitted
	if d := Decide(s, wfAppr1, ActionApprove, wfNow, ""); !d.OK || d.Next != StatusApproved {
		t.Fatalf("expected approved, got %+v", d)
	}
}

func TestDecideHighRiskNeedsTwoApprovers(t *testing.T) {
	s := baseState()
	s.Status = StatusSubmitted
	s.Risk = RiskHigh
	if d := Decide(s, wfAppr1, ActionApprove, wfNow, ""); !d.OK || d.Next != StatusSubmitted {
		t.Fatalf("expected submitted after 1st approval, got %+v", d)
	}
	s.ApproverIDs = []string{"a1"}
	if d := Decide(s, wfAppr1, ActionApprove, wfNow, ""); d.OK || d.Code != 409 {
		t.Fatalf("expected 409 for duplicate approver, got %+v", d)
	}
	if d := Decide(s, wfAppr2, ActionApprove, wfNow, ""); !d.OK || d.Next != StatusApproved {
		t.Fatalf("expected approved after 2nd approver, got %+v", d)
	}
}

func TestDecideRequiresCommentOnRejectAndFail(t *testing.T) {
	s := baseState()
	s.Status = StatusSubmitted
	if d := Decide(s, wfAppr1, ActionReject, wfNow, "   "); d.OK || d.Code != 422 {
		t.Fatalf("expected 422, got %+v", d)
	}
	if d := Decide(s, wfAppr1, ActionReject, wfNow, "no rollback plan"); !d.OK || d.Next != StatusRejected {
		t.Fatalf("expected rejected, got %+v", d)
	}
	s.Status = StatusInProgress
	if d := Decide(s, wfDev, ActionFail, wfNow, ""); d.OK || d.Code != 422 {
		t.Fatalf("expected 422, got %+v", d)
	}
}

func TestDecideChangeWindowEnforced(t *testing.T) {
	s := baseState()
	s.Status = StatusApproved
	if d := Decide(s, wfDev, ActionStart, wfNow, ""); !d.OK || d.Next != StatusInProgress {
		t.Fatalf("expected in_progress, got %+v", d)
	}
	before := time.Date(2026, 10, 14, 9, 59, 59, 0, time.UTC)
	after := time.Date(2026, 10, 14, 14, 0, 1, 0, time.UTC)
	if d := Decide(s, wfDev, ActionStart, before, ""); d.OK || d.Code != 422 {
		t.Fatalf("expected 422 before window, got %+v", d)
	}
	if d := Decide(s, wfDev, ActionStart, after, ""); d.OK || d.Code != 422 {
		t.Fatalf("expected 422 after window, got %+v", d)
	}
}

func TestDecideRollbackPermissions(t *testing.T) {
	s := baseState()
	s.Status = StatusFailed
	if d := Decide(s, wfAdmin, ActionRollback, wfNow, ""); !d.OK || d.Next != StatusRolledBack {
		t.Fatalf("expected rolled_back, got %+v", d)
	}
	if d := Decide(s, Actor{ID: "x", Role: users.RoleRequester}, ActionRollback, wfNow, ""); d.OK || d.Code != 403 {
		t.Fatalf("expected 403, got %+v", d)
	}
}

func TestAllowedActionsOwnerOnDraft(t *testing.T) {
	got := AllowedActions(baseState(), wfDev, wfNow)
	want := []Action{ActionSubmit, ActionCancel}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestAllowedActionsApproverOnSubmitted(t *testing.T) {
	s := baseState()
	s.Status = StatusSubmitted
	got := AllowedActions(s, wfAppr1, wfNow)
	want := []Action{ActionApprove, ActionReject}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
