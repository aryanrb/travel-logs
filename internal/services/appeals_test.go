package services

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

func (e *pubEnv) suspend(mod, user uuid.UUID, report *uuid.UUID) {
	e.t.Helper()
	if err := NewModerationService().Suspend(e.ctx, mod, user, types.RestrictInput{Reason: "spam", ReportID: report}); err != nil {
		e.t.Fatalf("suspend: %v", err)
	}
}

func (e *pubEnv) pendingAppealID(user uuid.UUID) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.ctx, "SELECT id FROM appeals WHERE user_id=$1 AND status='pending'", user).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestAppealSubmitRules(t *testing.T) {
	e := newPubEnv(t)
	svc := NewAppealService()
	mod := e.makeMod("apmod")
	u := e.user("apuser")

	err := svc.Submit(e.ctx, u, types.AppealInput{Body: "please"})
	wantStatus(t, err, 422)
	if !strings.Contains(err.Error(), "Only a suspended account can appeal.") {
		t.Fatalf("msg = %q", err)
	}
	e.suspend(mod, u, nil)
	if err := svc.Submit(e.ctx, u, types.AppealInput{Body: "please"}); err != nil {
		t.Fatal(err)
	}
	err = svc.Submit(e.ctx, u, types.AppealInput{Body: "again"})
	wantStatus(t, err, 409)
	if !strings.Contains(err.Error(), "You already have an appeal waiting.") {
		t.Fatalf("msg = %q", err)
	}
	u2 := e.user("apuser2")
	e.suspend(mod, u2, nil)
	wantStatus(t, svc.Submit(e.ctx, u2, types.AppealInput{Body: ""}), 422)
	wantStatus(t, svc.Submit(e.ctx, u2, types.AppealInput{Body: strings.Repeat("a", 2001)}), 422)
}

func TestAppealCooldown(t *testing.T) {
	e := newPubEnv(t)
	svc := NewAppealService()
	msvc := NewModerationService()
	mod := e.makeMod("cdmod")
	u := e.user("cduser")
	e.suspend(mod, u, nil)
	if err := svc.Submit(e.ctx, u, types.AppealInput{Body: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := msvc.RejectAppeal(e.ctx, mod, e.pendingAppealID(u), types.RejectAppealInput{Note: "no"}); err != nil {
		t.Fatal(err)
	}
	setHandled := func(ago time.Duration) {
		if _, err := e.pool.Exec(e.ctx, "UPDATE appeals SET handled_at=$2 WHERE user_id=$1", u, time.Now().Add(-ago)); err != nil {
			t.Fatal(err)
		}
	}
	setHandled(24 * time.Hour)
	err := svc.Submit(e.ctx, u, types.AppealInput{Body: "two"})
	wantStatus(t, err, 422)
	if !strings.Contains(err.Error(), "You can appeal again on ") {
		t.Fatalf("msg = %q", err)
	}
	r, err := svc.MyRestriction(e.ctx, u)
	if err != nil || r == nil {
		t.Fatalf("restriction: %v %v", r, err)
	}
	if r.CanAppeal || r.CanAppealAt == nil || r.Appeal == nil || r.Appeal.Status != "rejected" {
		t.Fatalf("unexpected %+v", r)
	}
	setHandled(72 * time.Hour)
	if r, _ = svc.MyRestriction(e.ctx, u); !r.CanAppeal || r.CanAppealAt != nil {
		t.Fatalf("expected can appeal: %+v", r)
	}
	if err := svc.Submit(e.ctx, u, types.AppealInput{Body: "two"}); err != nil {
		t.Fatal(err)
	}
	// Lift and suspend again: the old rejection no longer blocks.
	if err := msvc.RejectAppeal(e.ctx, mod, e.pendingAppealID(u), types.RejectAppealInput{Note: "no"}); err != nil {
		t.Fatal(err)
	}
	if err := msvc.Lift(e.ctx, mod, u); err != nil {
		t.Fatal(err)
	}
	e.suspend(mod, u, nil)
	if r, _ = svc.MyRestriction(e.ctx, u); !r.CanAppeal || r.Appeal != nil {
		t.Fatalf("old appeal should not count: %+v", r)
	}
	if err := svc.Submit(e.ctx, u, types.AppealInput{Body: "three"}); err != nil {
		t.Fatal(err)
	}
}

func TestAppealDecidedTwice(t *testing.T) {
	e := newPubEnv(t)
	svc := NewAppealService()
	msvc := NewModerationService()
	mod := e.makeMod("dtmod")
	u := e.user("dtuser")
	e.suspend(mod, u, nil)
	if err := svc.Submit(e.ctx, u, types.AppealInput{Body: "one"}); err != nil {
		t.Fatal(err)
	}
	id := e.pendingAppealID(u)
	wantStatus(t, msvc.RejectAppeal(e.ctx, mod, id, types.RejectAppealInput{Note: ""}), 422)
	wantStatus(t, msvc.RejectAppeal(e.ctx, mod, id, types.RejectAppealInput{Note: strings.Repeat("a", 501)}), 422)
	wantStatus(t, msvc.RejectAppeal(e.ctx, mod, uuid.New(), types.RejectAppealInput{Note: "x"}), 404)
	if err := msvc.RejectAppeal(e.ctx, mod, id, types.RejectAppealInput{Note: "nope"}); err != nil {
		t.Fatal(err)
	}
	err := msvc.RejectAppeal(e.ctx, mod, id, types.RejectAppealInput{Note: "nope"})
	wantStatus(t, err, 409)
	if !strings.Contains(err.Error(), "This appeal was already decided.") {
		t.Fatalf("msg = %q", err)
	}
	e.pool.Exec(e.ctx, "UPDATE appeals SET handled_at = now() - interval '3 days' WHERE user_id=$1", u)
	if err := svc.Submit(e.ctx, u, types.AppealInput{Body: "two"}); err != nil {
		t.Fatal(err)
	}
	id2 := e.pendingAppealID(u)
	if err := msvc.Lift(e.ctx, mod, u); err != nil {
		t.Fatal(err)
	}
	var st string
	if err := e.pool.QueryRow(e.ctx, "SELECT status FROM appeals WHERE id=$1", id2).Scan(&st); err != nil || st != "accepted" {
		t.Fatalf("status %q %v", st, err)
	}
}

func TestMyRestrictionSubject(t *testing.T) {
	e := newPubEnv(t)
	svc := NewAppealService()
	mod := e.makeMod("rsmod")
	reporter := e.user("rsrep")
	u := e.user("rsuser")
	trip := e.trip(u, "Alps", nil, nil)

	if r, err := svc.MyRestriction(e.ctx, u); err != nil || r != nil {
		t.Fatalf("active: %v %v", r, err)
	}
	e.suspend(mod, u, nil)
	r, err := svc.MyRestriction(e.ctx, u)
	if err != nil || r == nil || r.Subject != nil || r.Status != "suspended" || r.Reason != "spam" {
		t.Fatalf("no report: %+v %v", r, err)
	}

	cm := e.comment(trip, u, "bad words")
	rep := e.report(reporter, "comment", cm)
	e.suspend(mod, u, &rep)
	r, err = svc.MyRestriction(e.ctx, u)
	if err != nil || r.Subject == nil || r.Subject.Type != "comment" || r.Subject.Body == nil || *r.Subject.Body != "bad words" ||
		r.Subject.TripID == nil || *r.Subject.TripID != trip {
		t.Fatalf("comment subject: %+v %v", r.Subject, err)
	}
	b, _ := json.Marshal(r)
	if strings.Contains(strings.ToLower(string(b)), "report") {
		t.Fatalf("json leaks reporter: %s", b)
	}

	rep2 := e.report(reporter, "trip", trip)
	e.suspend(mod, u, &rep2)
	r, _ = svc.MyRestriction(e.ctx, u)
	if r.Subject == nil || r.Subject.Type != "trip" || r.Subject.Title == nil || *r.Subject.Title != "Alps" || *r.Subject.TripID != trip {
		t.Fatalf("trip subject: %+v", r.Subject)
	}
}

func TestListAppeals(t *testing.T) {
	e := newPubEnv(t)
	svc := NewAppealService()
	msvc := NewModerationService()
	mod := e.makeMod("lamod")
	a, b := e.user("laa"), e.user("lab")
	e.suspend(mod, a, nil)
	e.suspend(mod, b, nil)
	if err := svc.Submit(e.ctx, a, types.AppealInput{Body: "first"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := svc.Submit(e.ctx, b, types.AppealInput{Body: "second"}); err != nil {
		t.Fatal(err)
	}
	list, err := msvc.ListAppeals(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	ia, ib := -1, -1
	for i, ap := range list {
		switch ap.User.ID {
		case a:
			ia = i
			if ap.Body != "first" || ap.Reason == nil || *ap.Reason != "spam" || len(ap.History) == 0 {
				t.Fatalf("bad a: %+v", ap)
			}
		case b:
			ib = i
		}
	}
	if ia < 0 || ib < 0 || ia > ib {
		t.Fatalf("order: %d %d", ia, ib)
	}
}
