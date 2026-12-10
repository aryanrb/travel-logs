package services

import (
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

func i32p(i int32) *int32 { return &i }

// link upserts an invite link for a trip and returns its token.
func (e *pubEnv) link(owner, trip uuid.UUID, in types.InviteLinkInput) string {
	e.t.Helper()
	res, err := NewRSVPService().UpsertLink(e.ctx, trip, owner, in)
	if err != nil {
		e.t.Fatalf("upsert link: %v", err)
	}
	return res.Token
}

func (e *pubEnv) participantRow(trip, user uuid.UUID) (models.TripParticipant, bool) {
	e.t.Helper()
	uid := user
	p, err := e.q.GetParticipantByTripUser(e.ctx, models.GetParticipantByTripUserParams{TripID: trip, UserID: &uid})
	if err != nil {
		return p, false
	}
	return p, true
}

func (e *pubEnv) notifTypes(user uuid.UUID) []string {
	e.t.Helper()
	rows, err := e.q.ListNotifications(e.ctx, models.ListNotificationsParams{UserID: user, Lim: 100})
	if err != nil {
		e.t.Fatalf("list notifications: %v", err)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Type
	}
	return out
}

func hasType(types []string, want string) bool {
	for _, t := range types {
		if t == want {
			return true
		}
	}
	return false
}

// Going grants accepted access with the link role; Maybe grants viewer access;
// changing away from Going revokes access.
func TestRSVPGoingMaybeDecline(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	b := e.user("b")
	trip := e.trip(owner, "RSVP", nil, nil)
	token := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "collaborator"})

	ra, err := svc.Reply(e.ctx, token, a, "going", nil)
	if err != nil || ra.Status != "going" {
		t.Fatalf("a going = %+v, %v", ra, err)
	}
	if p, ok := e.participantRow(trip, a); !ok || p.Role != "collaborator" || p.Status != "accepted" {
		t.Fatalf("a should be an accepted collaborator: %+v ok=%v", p, ok)
	}

	rb, err := svc.Reply(e.ctx, token, b, "maybe", nil)
	if err != nil || rb.Status != "maybe" {
		t.Fatalf("b maybe = %+v, %v", rb, err)
	}
	if p, ok := e.participantRow(trip, b); !ok || p.Role != "viewer" || p.Status != "accepted" {
		t.Fatalf("b (maybe) should be an accepted viewer: %+v ok=%v", p, ok)
	}

	// a changes to declined → access revoked.
	if _, err := svc.Reply(e.ctx, token, a, "declined", nil); err != nil {
		t.Fatalf("a decline: %v", err)
	}
	if p, _ := e.participantRow(trip, a); p.Status != "revoked" {
		t.Fatalf("a access should be revoked after declining, got %q", p.Status)
	}

	// Owner received an 'rsvp' notification.
	if !hasType(e.notifTypes(owner), "rsvp") {
		t.Fatalf("owner should have an rsvp notification")
	}
}

// spots caps Going; the overflow waitlists; removing a Going promotes the earliest
// waitlisted person and notifies them.
func TestRSVPWaitlistAndPromotion(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	b := e.user("b")
	trip := e.trip(owner, "Waitlist", nil, nil)
	// 2 spots: the owner (going by default) and one more.
	token := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer", Spots: i32p(2)})

	if r, _ := svc.Reply(e.ctx, token, a, "going", nil); r.Status != "going" {
		t.Fatalf("a should be going, got %q", r.Status)
	}
	rb, _ := svc.Reply(e.ctx, token, b, "going", nil)
	if rb.Status != "waitlist" {
		t.Fatalf("b should be waitlisted (owner + a fill 2 spots), got %q", rb.Status)
	}
	if _, ok := e.participantRow(trip, b); ok {
		if p, _ := e.participantRow(trip, b); p.Status == "accepted" {
			t.Fatalf("waitlisted b must not have accepted access")
		}
	}

	// Owner removes a → b is promoted.
	rsvps, _ := svc.ListRSVPs(e.ctx, trip, owner)
	var aRSVP uuid.UUID
	for _, r := range rsvps.RSVPs {
		if r.UserID == a {
			aRSVP = r.ID
		}
	}
	if err := svc.DeleteRSVP(e.ctx, trip, aRSVP, owner); err != nil {
		t.Fatalf("delete a: %v", err)
	}
	after, _ := svc.ListRSVPs(e.ctx, trip, owner)
	for _, r := range after.RSVPs {
		if r.UserID == b && r.Status != "going" {
			t.Fatalf("b should be promoted to going, got %q", r.Status)
		}
	}
	if p, ok := e.participantRow(trip, b); !ok || p.Status != "accepted" {
		t.Fatalf("promoted b should have accepted access: %+v", p)
	}
	if !hasType(e.notifTypes(b), "waitlist_promoted") {
		t.Fatalf("promoted b should get a waitlist_promoted notification")
	}
}

// Approval mode holds replies as `requested` until the organiser approves.
func TestRSVPApprovalMode(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	trip := e.trip(owner, "Approval", nil, nil)
	token := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "approval", Role: "collaborator"})

	r, _ := svc.Reply(e.ctx, token, a, "going", nil)
	if r.Status != "requested" {
		t.Fatalf("approval-mode going should be requested, got %q", r.Status)
	}
	if _, ok := e.participantRow(trip, a); ok {
		if p, _ := e.participantRow(trip, a); p.Status == "accepted" {
			t.Fatalf("requested reply must not grant access yet")
		}
	}
	if !hasType(e.notifTypes(owner), "rsvp_request") {
		t.Fatalf("owner should get an rsvp_request notification")
	}

	// Approve → going + access.
	rsvps, _ := svc.ListRSVPs(e.ctx, trip, owner)
	if err := svc.Approve(e.ctx, trip, rsvps.RSVPs[0].ID, owner); err != nil {
		t.Fatalf("approve: %v", err)
	}
	after, _ := svc.ListRSVPs(e.ctx, trip, owner)
	if after.RSVPs[0].Status != "going" {
		t.Fatalf("approved reply should be going, got %q", after.RSVPs[0].Status)
	}
	if p, ok := e.participantRow(trip, a); !ok || p.Status != "accepted" || p.Role != "collaborator" {
		t.Fatalf("approved a should be an accepted collaborator: %+v", p)
	}
}

// Past reply_by closes the link to replies; reset rotates the token but keeps
// replies, and an inactive/old token 404s.
func TestRSVPClosedAndReset(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	b := e.user("b")

	// reply_by in the past → closed.
	past := types.Date(d(2026, 1, 1))
	closedTrip := e.trip(owner, "Closed", nil, nil)
	closedTok := e.link(owner, closedTrip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer", ReplyBy: &past})
	_, err := svc.Reply(e.ctx, closedTok, a, "going", nil)
	wantStatus(t, err, 403)

	// reset keeps replies; old token 404s.
	trip := e.trip(owner, "Reset", nil, nil)
	tok := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer"})
	if _, err := svc.Reply(e.ctx, tok, b, "going", nil); err != nil {
		t.Fatalf("b going: %v", err)
	}
	if _, err := svc.ResetLink(e.ctx, trip, owner); err != nil {
		t.Fatalf("reset: %v", err)
	}
	_, err = svc.Reply(e.ctx, tok, a, "going", nil) // old token
	wantStatus(t, err, 404)
	rsvps, _ := svc.ListRSVPs(e.ctx, trip, owner)
	if len(rsvps.RSVPs) != 1 || rsvps.RSVPs[0].UserID != b {
		t.Fatalf("reset must keep replies: %+v", rsvps.RSVPs)
	}
}

// The join page reports counts, going faces, my_rsvp, and planned cost from budget;
// an inactive link 404s.
func TestJoinInfo(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	trip := e.trip(owner, "Join", nil, nil)
	budget := int64(1800000)
	if err := e.q.SetTripBudget(e.ctx, models.SetTripBudgetParams{BudgetAmount: &budget, ID: trip}); err != nil {
		t.Fatalf("budget: %v", err)
	}
	tok := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer"})
	if _, err := svc.Reply(e.ctx, tok, a, "going", nil); err != nil {
		t.Fatalf("a going: %v", err)
	}

	info, err := svc.JoinInfo(e.ctx, tok, &a, nil)
	if err != nil {
		t.Fatalf("join info: %v", err)
	}
	// The owner counts as going too, unless they're only organising.
	if info.Counts.Going != 2 || len(info.GoingPeople) != 2 {
		t.Fatalf("counts/going_people wrong: %+v", info)
	}
	if info.MyRSVP == nil || *info.MyRSVP != "going" {
		t.Fatalf("my_rsvp should be going: %v", info.MyRSVP)
	}
	// 2 going → planned = budget / max(1, going) = 900,000.
	if info.PlannedCostPerPerson == nil || *info.PlannedCostPerPerson != 900000 {
		t.Fatalf("planned_cost_per_person = %v, want 900000", info.PlannedCostPerPerson)
	}

	// Inactive link → 404.
	if _, err := svc.UpsertLink(e.ctx, trip, owner, types.InviteLinkInput{Active: false, JoinMode: "anyone", Role: "viewer"}); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	_, err = svc.JoinInfo(e.ctx, tok, &a, nil)
	wantStatus(t, err, 404)
}

// The owner counts as going (and takes a spot) unless they say they're only
// organising; stepping out frees their spot for the waitlist.
func TestOwnerGoing(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	b := e.user("b")
	trip := e.trip(owner, "Owner going", nil, nil)
	token := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer", Spots: i32p(2)})

	info, err := svc.JoinInfo(e.ctx, token, nil, nil)
	if err != nil || info.Counts.Going != 1 || len(info.GoingPeople) != 1 {
		t.Fatalf("owner should count as going by default: %+v %v", info, err)
	}
	if r, _ := svc.Reply(e.ctx, token, a, "going", nil); r.Status != "going" {
		t.Fatalf("a should be going, got %q", r.Status)
	}
	if r, _ := svc.Reply(e.ctx, token, b, "going", nil); r.Status != "waitlist" {
		t.Fatalf("b should be waitlisted, got %q", r.Status)
	}

	// Only the owner can change it.
	wantStatus(t, svc.SetOwnerGoing(e.ctx, trip, a, false), 403)

	// The owner steps out → b takes the spot, and the owner leaves the count.
	if err := svc.SetOwnerGoing(e.ctx, trip, owner, false); err != nil {
		t.Fatalf("owner not going: %v", err)
	}
	if !hasType(e.notifTypes(b), "waitlist_promoted") {
		t.Fatalf("b should be promoted when the owner steps out")
	}
	info, _ = svc.JoinInfo(e.ctx, token, nil, nil)
	if info.Counts.Going != 2 || info.GoingPeople[0].Name == "owner" {
		t.Fatalf("going should be a and b only: %+v", info)
	}
	// Saying it again changes nothing.
	if err := svc.SetOwnerGoing(e.ctx, trip, owner, false); err != nil {
		t.Fatal(err)
	}
}

// Everyone on the trip sees who's going; requests awaiting approval are the owner's
// alone, and people outside the trip see nothing.
func TestRSVPListVisibleToMembers(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	a := e.user("a")
	c := e.user("c")
	outsider := e.user("outsider")
	trip := e.trip(owner, "Members", nil, nil)
	token := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer"})
	if r, _ := svc.Reply(e.ctx, token, a, "going", nil); r.Status != "going" {
		t.Fatalf("a should be going, got %q", r.Status)
	}
	token = e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "approval", Role: "viewer"})
	if r, _ := svc.Reply(e.ctx, token, c, "going", nil); r.Status != "requested" {
		t.Fatalf("c should be requested, got %q", r.Status)
	}

	mine, err := svc.ListRSVPs(e.ctx, trip, a)
	if err != nil {
		t.Fatalf("member list: %v", err)
	}
	if len(mine.RSVPs) != 1 || mine.RSVPs[0].UserID != a {
		t.Fatalf("member should see only a's reply, not the request: %+v", mine.RSVPs)
	}
	all, _ := svc.ListRSVPs(e.ctx, trip, owner)
	if len(all.RSVPs) != 2 {
		t.Fatalf("owner should see both replies: %+v", all.RSVPs)
	}
	if _, err := svc.ListRSVPs(e.ctx, trip, outsider); err == nil {
		t.Fatalf("outsider must not list replies")
	}
}

// Collaborators can see the invite link to share it, but only the owner changes it;
// viewers and outsiders can't see it.
func TestInviteLinkSharing(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	collab := e.user("collab")
	viewer := e.user("viewer")
	outsider := e.user("outsider")
	trip := e.trip(owner, "Share", nil, nil)
	e.participant(trip, collab, RoleCollaborator, "accepted")
	e.participant(trip, viewer, RoleViewer, "accepted")
	tok := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer"})

	got, err := svc.GetLink(e.ctx, trip, collab)
	if err != nil || got.Token != tok {
		t.Fatalf("collaborator should see the link: %v %+v", err, got)
	}
	_, err = svc.GetLink(e.ctx, trip, viewer)
	wantStatus(t, err, 403)
	_, err = svc.GetLink(e.ctx, trip, outsider)
	wantStatus(t, err, 403)
	_, err = svc.UpsertLink(e.ctx, trip, collab, types.InviteLinkInput{Active: false, JoinMode: "anyone", Role: "viewer"})
	wantStatus(t, err, 403)
	_, err = svc.ResetLink(e.ctx, trip, collab)
	wantStatus(t, err, 403)
}

// `from` names who shared the link, but only when they can share it (owner or
// collaborator); anyone else is ignored so a link can't claim a stranger invited you.
func TestJoinInvitedBy(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	collab := e.user("collab")
	viewer := e.user("viewer")
	outsider := e.user("outsider")
	trip := e.trip(owner, "From", nil, nil)
	desc := "Day 1: walk"
	if _, err := e.pool.Exec(e.ctx, "UPDATE trips SET description=$1 WHERE id=$2", desc, trip); err != nil {
		t.Fatalf("description: %v", err)
	}
	e.participant(trip, collab, RoleCollaborator, "accepted")
	e.participant(trip, viewer, RoleViewer, "accepted")
	tok := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer"})

	info, err := svc.JoinInfo(e.ctx, tok, nil, &collab)
	if err != nil {
		t.Fatalf("join info: %v", err)
	}
	if info.InvitedBy == nil || info.InvitedBy.Name != "collab" {
		t.Fatalf("invited_by should be the collaborator: %+v", info.InvitedBy)
	}
	if info.Trip.Description == nil || *info.Trip.Description != desc {
		t.Fatalf("description missing: %v", info.Trip.Description)
	}
	for _, from := range []*uuid.UUID{nil, &owner, &viewer, &outsider} {
		info, err := svc.JoinInfo(e.ctx, tok, nil, from)
		if err != nil {
			t.Fatalf("join info: %v", err)
		}
		if info.InvitedBy != nil {
			t.Fatalf("invited_by should be empty for %v: %+v", from, info.InvitedBy)
		}
	}
}

// A reply through a collaborator's link remembers them (the first one to bring
// someone keeps the credit); the owner, viewers, strangers and yourself don't count.
func TestReplyRemembersInviter(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRSVPService()
	owner := e.user("owner")
	asha := e.user("asha")
	ravi := e.user("ravi")
	viewer := e.user("viewer")
	a := e.user("a")
	b := e.user("b")
	trip := e.trip(owner, "Credit", nil, nil)
	e.participant(trip, asha, RoleCollaborator, "accepted")
	e.participant(trip, ravi, RoleCollaborator, "accepted")
	e.participant(trip, viewer, RoleViewer, "accepted")
	tok := e.link(owner, trip, types.InviteLinkInput{Active: true, JoinMode: "anyone", Role: "viewer"})

	if _, err := svc.Reply(e.ctx, tok, a, "maybe", &asha); err != nil {
		t.Fatalf("a maybe: %v", err)
	}
	if _, err := svc.Reply(e.ctx, tok, a, "going", &ravi); err != nil {
		t.Fatalf("a going: %v", err)
	}
	if _, err := svc.Reply(e.ctx, tok, b, "going", &viewer); err != nil {
		t.Fatalf("b going: %v", err)
	}

	list, err := svc.ListRSVPs(e.ctx, trip, owner)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	by := map[uuid.UUID]*string{}
	for _, r := range list.RSVPs {
		by[r.UserID] = r.InvitedByName
	}
	if by[a] == nil || *by[a] != "asha" {
		t.Fatalf("a should be credited to asha: %v", by[a])
	}
	if by[b] != nil {
		t.Fatalf("a viewer's link shouldn't credit them: %v", *by[b])
	}
}
