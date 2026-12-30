package services

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

// guestTrip: owner Asha pays a 900 jeep (Asha, Bishal, Ramesh: 300 each), guest Ramesh pays a 600 teahouse
// (Asha, Ramesh), member Bishal pays a 300 permit (Ramesh alone). Asha +300, Bishal 0, Ramesh −300.
type guestFixture struct {
	owner, member, trip, guest uuid.UUID
}

func guestTrip(e *pubEnv) guestFixture {
	e.t.Helper()
	f := guestFixture{owner: e.user("Asha Gurung"), member: e.user("Bishal Rai")}
	f.trip = e.trip(f.owner, "Mardi Himal", tp(nepalDay(-6)), tp(nepalDay(-2)))
	e.participant(f.trip, f.member, "collaborator", "accepted")
	g, err := e.q.UpsertExternalPayer(e.ctx, models.UpsertExternalPayerParams{TripID: f.trip, Name: "Ramesh Thapa", Contact: sp("+977 9800000000")})
	if err != nil {
		e.t.Fatal(err)
	}
	f.guest = g.ID
	if _, err := e.pool.Exec(e.ctx, "UPDATE users SET payment_note='eSewa 9811111111' WHERE id=$1", f.member); err != nil {
		e.t.Fatal(err)
	}
	ex := NewExpenseService()
	add := func(by uuid.UUID, payer types.PartyRef, title string, amount int64, among ...types.ShareInput) {
		e.t.Helper()
		if _, err := ex.Create(e.ctx, f.trip, by, types.ExpenseInput{
			Title: title, Amount: amount, Date: types.Date(nepalDay(-4)), PaidBy: payer, SplitMethod: "equal", SharedAmong: among,
		}); err != nil {
			e.t.Fatalf("add %s: %v", title, err)
		}
	}
	u := func(id uuid.UUID) types.ShareInput { return types.ShareInput{UserID: &id} }
	x := types.ShareInput{ExternalID: &f.guest}
	add(f.owner, types.PartyRef{UserID: &f.owner}, "Jeep", 900, u(f.owner), u(f.member), x)
	add(f.owner, types.PartyRef{ExternalID: &f.guest}, "Teahouse", 600, u(f.owner), x)
	add(f.member, types.PartyRef{UserID: &f.member}, "Permit", 300, x)
	if _, err := e.q.InsertEntry(e.ctx, models.InsertEntryParams{TripID: f.trip, Title: "Drive to Kande", EntryDate: nepalDay(-6), CreatedBy: f.owner}); err != nil {
		e.t.Fatal(err)
	}
	return f
}

func TestGuestLinkIsReusedAndNeedsContributor(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	viewer := e.user("Viewer")
	e.participant(f.trip, viewer, "viewer", "accepted")
	svc := NewGuestService()
	_, err := svc.Link(e.ctx, f.trip, f.guest, viewer)
	wantStatus(t, err, 403)
	a, err := svc.Link(e.ctx, f.trip, f.guest, f.member)
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	if err != nil || b.Code != a.Code || len(a.Code) != 22 {
		t.Fatalf("want one 22-char code reused; got %q then %q (%v)", a.Code, b.Code, err)
	}
	other := e.trip(f.owner, "Other", nil, nil)
	_, err = svc.Link(e.ctx, other, f.guest, f.owner)
	wantStatus(t, err, 404)
}

func TestGuestLinkReset(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	old, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	_, err := svc.ResetLink(e.ctx, f.trip, f.guest, f.member)
	wantStatus(t, err, 403)
	fresh, err := svc.ResetLink(e.ctx, f.trip, f.guest, f.owner)
	if err != nil || fresh.Code == old.Code {
		t.Fatalf("want a new code: %v", err)
	}
	_, err = svc.Page(e.ctx, old.Code, nil)
	wantStatus(t, err, 404)
	if _, err := svc.Page(e.ctx, fresh.Code, nil); err != nil {
		t.Fatal(err)
	}
}

func TestGuestPage(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, err := svc.Page(e.ctx, l.Code, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Guest.Name != "Ramesh" || p.Trip.Title != "Mardi Himal" || p.Net != -300 {
		t.Fatalf("guest %q trip %q net %d; want Ramesh (first name only), Mardi Himal, -300", p.Guest.Name, p.Trip.Title, p.Net)
	}
	// Balances: Asha paid 900, share 300+300 → +300; Bishal paid 300, share 300 → 0; Ramesh −300. Ramesh pays Asha.
	if len(p.Pay) != 1 || p.Pay[0].ToName != "Asha" || p.Pay[0].Amount != 300 || len(p.Receive) != 0 {
		t.Fatalf("want one payment of 300 to Asha; got pay %+v receive %+v", p.Pay, p.Receive)
	}
	shares := map[string]int64{}
	for _, x := range p.Expenses {
		shares[x.Title] = x.MyShare
	}
	if len(p.Expenses) != 3 || shares["Jeep"] != 300 || shares["Teahouse"] != 300 || shares["Permit"] != 300 {
		t.Fatalf("want his three costs at 300 each; got %+v", p.Expenses)
	}
	if len(p.Plan) != 1 || p.Plan[0].Title != "Drive to Kande" {
		t.Fatalf("want the plan; got %+v", p.Plan)
	}
	var going []string
	for _, g := range p.Going {
		going = append(going, g.Name)
	}
	if strings.Join(going, ",") != "Asha,Bishal,Ramesh" {
		t.Fatalf("want first names of everyone travelling incl. guests; got %v", going)
	}
}

func TestGuestPagePaymentDetails(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	// Make Ramesh owe Bishal instead: Bishal pays 600 more, shared by Ramesh alone.
	if _, err := NewExpenseService().Create(e.ctx, f.trip, f.member, types.ExpenseInput{
		Title: "Guide", Amount: 600, Date: types.Date(nepalDay(-3)), PaidBy: types.PartyRef{UserID: &f.member},
		SplitMethod: "equal", SharedAmong: []types.ShareInput{{ExternalID: &f.guest}},
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, _ := svc.Page(e.ctx, l.Code, nil)
	var toBishal *types.GuestPay
	for i := range p.Pay {
		if p.Pay[i].ToName == "Bishal" {
			toBishal = &p.Pay[i]
		}
	}
	if toBishal == nil || toBishal.PaymentNote == nil || *toBishal.PaymentNote != "eSewa 9811111111" {
		t.Fatalf("want Bishal's payment note on the line paying him; got %+v", p.Pay)
	}
}

func TestGuestPageHasNoIdsOrEmails(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, _ := svc.Page(e.ctx, l.Code, nil)
	raw, _ := json.Marshal(p)
	s := string(raw)
	for _, id := range []uuid.UUID{f.owner, f.member, f.trip, f.guest} {
		if strings.Contains(s, id.String()) {
			t.Fatalf("guest page leaks an id: %s", s)
		}
	}
	if strings.Contains(s, "@") || strings.Contains(s, "Gurung") || strings.Contains(s, "Thapa") || strings.Contains(s, "9800000000") {
		t.Fatalf("guest page leaks an email, surname or the guest's contact: %s", s)
	}
}

func TestGuestPageHidesHiddenMembers(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	if _, err := e.pool.Exec(e.ctx, "UPDATE trip_participants SET hide_on_public=true WHERE trip_id=$1 AND user_id=$2", f.trip, f.member); err != nil {
		t.Fatal(err)
	}
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, _ := svc.Page(e.ctx, l.Code, nil)
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "Bishal") {
		t.Fatalf("a member who hid their name shows: %s", raw)
	}
}

func TestGuestPageStopsWhenOwnerSuspended(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	if _, err := e.pool.Exec(e.ctx, "UPDATE users SET account_status='suspended' WHERE id=$1", f.owner); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Page(e.ctx, l.Code, nil)
	wantStatus(t, err, 404)
}

func TestGuestPagePool(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	if _, err := e.pool.Exec(e.ctx, "INSERT INTO trip_pools (trip_id, collector_id, per_person) VALUES ($1,$2,1000)", f.trip, f.member); err != nil {
		t.Fatal(err)
	}
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, _ := svc.Page(e.ctx, l.Code, nil)
	for _, x := range p.Pay {
		if x.ToName != "Bishal" {
			t.Fatalf("with a pool everyone pays its collector; got %+v", p.Pay)
		}
	}
	if len(p.Pay) == 0 {
		t.Fatal("Ramesh still owes, via the pool")
	}
}

// nets returns every party's balance on the trip, keyed by display name.
func nets(e *pubEnv, trip uuid.UUID) map[string]int64 {
	e.t.Helper()
	b, err := computeTripBalances(e.ctx, e.q, trip)
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]int64{}
	for _, x := range b {
		out[x.Party.Name] = x.Net
	}
	return out
}

func guestCount(e *pubEnv, trip uuid.UUID) int {
	gs, err := e.q.ListExternalPayers(e.ctx, trip)
	if err != nil {
		e.t.Fatal(err)
	}
	return len(gs)
}

func TestGuestJoinMovesMoneyAndKeepsBalances(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	before := nets(e, f.trip)
	ramesh := e.user("Ramesh T")
	tripID, err := svc.Join(e.ctx, l.Code, ramesh)
	if err != nil || tripID != f.trip {
		t.Fatalf("join: %v %v", tripID, err)
	}
	after := nets(e, f.trip)
	if after["Ramesh T"] != before["Ramesh Thapa"] || after["Asha Gurung"] != before["Asha Gurung"] || after["Bishal Rai"] != before["Bishal Rai"] {
		t.Fatalf("balances changed: before %v after %v", before, after)
	}
	if _, ok := after["Ramesh Thapa"]; ok || guestCount(e, f.trip) != 0 {
		t.Fatalf("the guest should be gone: %v", after)
	}
	_, err = svc.Page(e.ctx, l.Code, nil)
	wantStatus(t, err, 404)
	p, err := e.q.GetParticipantByTripUser(e.ctx, models.GetParticipantByTripUserParams{TripID: f.trip, UserID: &ramesh})
	if err != nil || p.Status != "accepted" || p.Role != "viewer" {
		t.Fatalf("want an accepted viewer: %+v %v", p, err)
	}
	joins, err := svc.ListJoins(e.ctx, f.trip, f.owner)
	if err != nil || len(joins) != 1 || joins[0].Name != "Ramesh Thapa" || joins[0].UserName != "Ramesh T" {
		t.Fatalf("want the join listed for the owner: %+v %v", joins, err)
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, "SELECT count(*) FROM notifications WHERE user_id=$1 AND type='guest_joined' AND detail='Ramesh Thapa'", f.owner).Scan(&n); err != nil || n != 1 {
		t.Fatalf("want one guest_joined notification for the owner, got %d (%v)", n, err)
	}
}

func TestGuestJoinRefusesPeopleOnTrip(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	_, err := svc.Join(e.ctx, l.Code, f.owner)
	wantStatus(t, err, 409)
	_, err = svc.Join(e.ctx, l.Code, f.member)
	wantStatus(t, err, 409)
	if guestCount(e, f.trip) != 1 {
		t.Fatal("the guest must still be there")
	}
}

func TestGuestJoinRefusesRemovedMember(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	gone := e.user("Gone")
	e.participant(f.trip, gone, "viewer", "revoked")
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	_, err := svc.Join(e.ctx, l.Code, gone)
	wantStatus(t, err, 403)
}

func TestGuestJoinPendingInviteKeepsRole(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	invited := e.user("Invited")
	e.participant(f.trip, invited, "collaborator", "pending")
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	if _, err := svc.Join(e.ctx, l.Code, invited); err != nil {
		t.Fatal(err)
	}
	p, _ := e.q.GetParticipantByTripUser(e.ctx, models.GetParticipantByTripUserParams{TripID: f.trip, UserID: &invited})
	if p.Status != "accepted" || p.Role != "collaborator" {
		t.Fatalf("want accepted collaborator, got %s %s", p.Status, p.Role)
	}
}

func TestGuestMergeIntoMember(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	// A repayment from Ramesh to Asha that becomes one to herself once merged.
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO settlements (trip_id, from_external_id, to_user_id, amount, status, recorded_by, settled_date)
		VALUES ($1,$2,$3,100,'completed',$3,current_date)`, f.trip, f.guest, f.owner); err != nil {
		t.Fatal(err)
	}
	before := nets(e, f.trip)
	svc := NewGuestService()
	err := svc.Merge(e.ctx, f.trip, f.guest, f.owner, f.member) // a member, not the owner, asking
	wantStatus(t, err, 403)
	if err := svc.Merge(e.ctx, f.trip, f.guest, f.owner, f.owner); err != nil {
		t.Fatal(err)
	}
	after := nets(e, f.trip)
	if after["Asha Gurung"] != before["Asha Gurung"]+before["Ramesh Thapa"] || after["Bishal Rai"] != before["Bishal Rai"] {
		t.Fatalf("merged balance should be the sum: before %v after %v", before, after)
	}
	var jeepShare int64
	var method string
	if err := e.pool.QueryRow(e.ctx, `SELECT s.amount, e.split_method FROM expense_shares s JOIN expenses e ON e.id=s.expense_id
		WHERE e.trip_id=$1 AND e.title='Jeep' AND s.user_id=$2`, f.trip, f.owner).Scan(&jeepShare, &method); err != nil || jeepShare != 600 || method != "custom" {
		t.Fatalf("shared jeep: want Asha's share 600 and a custom split, got %d %s (%v)", jeepShare, method, err)
	}
	var self int
	_ = e.pool.QueryRow(e.ctx, "SELECT count(*) FROM settlements WHERE trip_id=$1 AND from_user_id=to_user_id", f.trip).Scan(&self)
	if self != 0 || guestCount(e, f.trip) != 0 {
		t.Fatalf("self-repayment and guest should be gone (self %d, guests %d)", self, guestCount(e, f.trip))
	}
	stranger := e.user("Stranger")
	g2, _ := e.q.UpsertExternalPayer(e.ctx, models.UpsertExternalPayerParams{TripID: f.trip, Name: "Sita"})
	err = svc.Merge(e.ctx, f.trip, g2.ID, stranger, f.owner)
	wantStatus(t, err, 400)
}

func TestGuestJoinUndo(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	before := nets(e, f.trip)
	ramesh := e.user("Ramesh T")
	if _, err := svc.Join(e.ctx, l.Code, ramesh); err != nil {
		t.Fatal(err)
	}
	// After joining he records a repayment to Asha; undo hands it back to the guest too.
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO settlements (trip_id, from_user_id, to_user_id, amount, status, recorded_by, settled_date)
		VALUES ($1,$2,$3,100,'completed',$2,current_date)`, f.trip, ramesh, f.owner); err != nil {
		t.Fatal(err)
	}
	joins, _ := svc.ListJoins(e.ctx, f.trip, f.owner)
	err := svc.Undo(e.ctx, f.trip, joins[0].ID, f.member)
	wantStatus(t, err, 403)
	if err := svc.Undo(e.ctx, f.trip, joins[0].ID, f.owner); err != nil {
		t.Fatal(err)
	}
	after := nets(e, f.trip)
	if after["Ramesh Thapa"] != before["Ramesh Thapa"]+100 || after["Asha Gurung"] != before["Asha Gurung"]-100 {
		t.Fatalf("undo should give the guest everything back: before %v after %v", before, after)
	}
	if _, ok := after["Ramesh T"]; ok {
		t.Fatalf("the account should hold nothing on the trip: %v", after)
	}
	gs, _ := e.q.ListExternalPayers(e.ctx, f.trip)
	if len(gs) != 1 || gs[0].Contact == nil || *gs[0].Contact != "+977 9800000000" {
		t.Fatalf("want the guest back with their contact: %+v", gs)
	}
	p, _ := e.q.GetParticipantByTripUser(e.ctx, models.GetParticipantByTripUserParams{TripID: f.trip, UserID: &ramesh})
	if p.Status != "revoked" {
		t.Fatalf("want the account removed, got %s", p.Status)
	}
	err = svc.Undo(e.ctx, f.trip, joins[0].ID, f.owner)
	wantStatus(t, err, 404)
	if left, _ := svc.ListJoins(e.ctx, f.trip, f.owner); len(left) != 0 {
		t.Fatalf("an undone join is no longer listed: %+v", left)
	}
}

func TestGuestJoinUndoNameTaken(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	ramesh := e.user("Ramesh T")
	if _, err := svc.Join(e.ctx, l.Code, ramesh); err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.UpsertExternalPayer(e.ctx, models.UpsertExternalPayerParams{TripID: f.trip, Name: "Ramesh Thapa"}); err != nil {
		t.Fatal(err)
	}
	joins, _ := svc.ListJoins(e.ctx, f.trip, f.owner)
	if err := svc.Undo(e.ctx, f.trip, joins[0].ID, f.owner); err != nil {
		t.Fatal(err)
	}
	if _, ok := nets(e, f.trip)["Ramesh Thapa (2)"]; !ok {
		t.Fatalf("want the restored guest under a free name: %v", nets(e, f.trip))
	}
}

func TestGuestJoinUndoRefusedForPoolCollector(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	ramesh := e.user("Ramesh T")
	if _, err := svc.Join(e.ctx, l.Code, ramesh); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, "INSERT INTO trip_pools (trip_id, collector_id, per_person) VALUES ($1,$2,1000)", f.trip, ramesh); err != nil {
		t.Fatal(err)
	}
	joins, _ := svc.ListJoins(e.ctx, f.trip, f.owner)
	err := svc.Undo(e.ctx, f.trip, joins[0].ID, f.owner)
	wantStatus(t, err, 409)
}

func TestGuestPageHidesQRAddress(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	// An uploaded QR's address names its uploader; it must be served through the backend instead.
	qr := "https://ik.imagekit.io/demo/trip-photos/" + f.owner.String() + "/qr.png"
	if _, err := e.pool.Exec(e.ctx, "UPDATE users SET payment_qr=$1 WHERE id=$2", qr, f.owner); err != nil {
		t.Fatal(err)
	}
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, _ := svc.Page(e.ctx, l.Code, nil)
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), f.owner.String()) || strings.Contains(string(raw), "imagekit") {
		t.Fatalf("the QR address leaks the payee's id: %s", raw)
	}
	if len(p.Pay) != 1 || p.Pay[0].PaymentQRPath == nil || *p.Pay[0].PaymentQRPath != "/v1/public/guests/"+l.Code+"/qr/0" {
		t.Fatalf("want the QR served at /v1/public/guests/<code>/qr/0; got %+v", p.Pay)
	}
	src, err := svc.qrSource(e.ctx, l.Code, 0)
	if err != nil || src != qr+"?tr=w-1200,f-jpg" {
		t.Fatalf("the backend should fetch the original QR: %q %v", src, err)
	}
}

func TestGuestPageKnowsWhoIsLooking(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	gone, stranger := e.user("Gone"), e.user("Stranger")
	e.participant(f.trip, gone, "viewer", "revoked")
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	for _, c := range []struct {
		who  *uuid.UUID
		want string
	}{{&f.owner, "on_trip"}, {&f.member, "on_trip"}, {&gone, "removed"}, {&stranger, ""}, {nil, ""}} {
		p, err := svc.Page(e.ctx, l.Code, c.who)
		if err != nil || p.Viewer != c.want {
			t.Fatalf("viewer %v: got %q (%v), want %q", c.who, p.Viewer, err, c.want)
		}
	}
}

func TestGuestPageCountsWaitingRepayment(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	// Ramesh owes Asha 300 and says he paid 200; Asha hasn't confirmed it yet.
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO settlements (trip_id, from_external_id, to_user_id, amount, status, recorded_by, settled_date)
		VALUES ($1,$2,$3,200,'pending',$3,current_date)`, f.trip, f.guest, f.owner); err != nil {
		t.Fatal(err)
	}
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	p, _ := svc.Page(e.ctx, l.Code, nil)
	if p.Net != -100 || p.Waiting != 200 || len(p.Pay) != 1 || p.Pay[0].Amount != 100 {
		t.Fatalf("want net -100 with 200 waiting and a 100 payment left; got net %d waiting %d pay %+v", p.Net, p.Waiting, p.Pay)
	}
}

func TestGuestJoinTwiceAtOnce(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	users := make([]uuid.UUID, 6)
	for i := range users {
		users[i] = e.user("Tapper")
	}
	errs := make(chan error, len(users))
	start := make(chan struct{})
	for _, u := range users {
		go func(u uuid.UUID) {
			<-start
			_, err := svc.Join(e.ctx, l.Code, u)
			errs <- err
		}(u)
	}
	close(start)
	ok := 0
	for range users {
		if err := <-errs; err == nil {
			ok++
		}
	}
	var members, joins int
	_ = e.pool.QueryRow(e.ctx, "SELECT count(*) FROM trip_participants WHERE trip_id=$1 AND user_id = ANY($2)", f.trip, users).Scan(&members)
	_ = e.pool.QueryRow(e.ctx, "SELECT count(*) FROM guest_joins WHERE trip_id=$1", f.trip).Scan(&joins)
	if ok != 1 || members != 1 || joins != 1 {
		t.Fatalf("exactly one person may take over the guest: %d joined, %d became members, %d joins recorded", ok, members, joins)
	}
}

func TestGuestJoinAcceptsEmailInvite(t *testing.T) {
	e := newPubEnv(t)
	f := guestTrip(e)
	ramesh := e.user("Ramesh T")
	var email string
	if err := e.pool.QueryRow(e.ctx, "SELECT email FROM users WHERE id=$1", ramesh).Scan(&email); err != nil {
		t.Fatal(err)
	}
	tok := uuid.NewString()
	if _, err := e.q.InsertParticipant(e.ctx, models.InsertParticipantParams{TripID: f.trip, InvitedEmail: sp(strings.ToUpper(email)), Role: "collaborator", Status: "pending", InviteToken: &tok}); err != nil {
		t.Fatal(err)
	}
	svc := NewGuestService()
	l, _ := svc.Link(e.ctx, f.trip, f.guest, f.owner)
	if _, err := svc.Join(e.ctx, l.Code, ramesh); err != nil {
		t.Fatal(err)
	}
	var rows int
	var role, status string
	_ = e.pool.QueryRow(e.ctx, "SELECT count(*) FROM trip_participants WHERE trip_id=$1 AND (user_id=$2 OR invite_token=$3)", f.trip, ramesh, tok).Scan(&rows)
	_ = e.pool.QueryRow(e.ctx, "SELECT role, status FROM trip_participants WHERE invite_token=$1", tok).Scan(&role, &status)
	if rows != 1 || role != "collaborator" || status != "accepted" {
		t.Fatalf("the email invite should be accepted with its role, not a second row: rows %d, %s %s", rows, role, status)
	}
}
