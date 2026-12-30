package services

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"travel-service/internal/models"
)

func nepalDay(offset int) time.Time {
	loc, _ := time.LoadLocation("Asia/Kathmandu")
	y, m, dd := time.Now().In(loc).Date()
	return time.Date(y, m, dd+offset, 0, 0, 0, 0, time.UTC)
}

func TestTripEnded(t *testing.T) {
	now := time.Now()
	if !tripEnded(models.Trip{EndDate: tp(nepalDay(-1))}, now) {
		t.Error("a trip that ended yesterday (Nepal) should count as ended")
	}
	if tripEnded(models.Trip{EndDate: tp(nepalDay(0))}, now) {
		t.Error("a trip ending today hasn't ended yet")
	}
	if tripEnded(models.Trip{}, now) {
		t.Error("a trip without an end date never counts as ended")
	}
}

// cardTrip makes a finished trip with a start, two stops and one more traveller.
func cardTrip(e *pubEnv) (owner, member uuid.UUID, trip uuid.UUID) {
	owner, member = e.user("owner"), e.user("member")
	trip = e.trip(owner, "Mardi Himal", tp(nepalDay(-6)), tp(nepalDay(-2)))
	e.participant(trip, member, "viewer", "accepted")
	if _, err := e.pool.Exec(e.ctx, "UPDATE trips SET start_location='Pokhara' WHERE id=$1", trip); err != nil {
		e.t.Fatal(err)
	}
	for i, n := range []string{"High Camp", "Siding"} {
		if _, err := e.q.InsertDestination(e.ctx, models.InsertDestinationParams{TripID: trip, Name: n, SortOrder: int32(i)}); err != nil {
			e.t.Fatal(err)
		}
	}
	return owner, member, trip
}

func TestCardLinkNeedsEndedTrip(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner := e.user("owner")
	soon := e.trip(owner, "Soon", tp(nepalDay(1)), tp(nepalDay(3)))
	if _, err := svc.GetOrCreate(e.ctx, soon, owner); err == nil {
		t.Fatal("a trip that hasn't ended can't have a card")
	} else {
		wantStatus(t, err, 422)
	}
	undated := e.trip(owner, "Someday", nil, nil)
	if _, err := svc.GetOrCreate(e.ctx, undated, owner); err == nil {
		t.Fatal("a trip without an end date can't have a card")
	}
}

func TestCardLinkIsReused(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, member, trip := cardTrip(e)
	a, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Code) != 22 {
		t.Fatalf("code %q should be 22 characters", a.Code)
	}
	b, err := svc.GetOrCreate(e.ctx, trip, member)
	if err != nil {
		t.Fatal(err)
	}
	if a.Code != b.Code {
		t.Fatalf("the code should be reused, got %q then %q", a.Code, b.Code)
	}
	if _, err := svc.GetOrCreate(e.ctx, trip, e.user("stranger")); err == nil {
		t.Fatal("someone not on the trip can't make its card")
	}
}

func TestCardHeadline(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, _, trip := cardTrip(e)
	e.expense(trip, owner, 30000, "food", false)
	link, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.Headline(e.ctx, link.Code)
	if err != nil {
		t.Fatal(err)
	}
	if c.Trip.Title != "Mardi Himal" || c.Trip.StartLocation == nil || *c.Trip.StartLocation != "Pokhara" {
		t.Fatalf("headline trip = %+v", c.Trip)
	}
	if len(c.Destinations) != 2 || c.Destinations[0].Name != "High Camp" || c.Destinations[1].Name != "Siding" {
		t.Fatalf("destinations = %+v", c.Destinations)
	}
	if c.Travellers != 2 {
		t.Fatalf("travellers = %d, want 2", c.Travellers)
	}
	if c.CostPerPerson != nil {
		t.Fatal("a private trip's card never shows costs")
	}
	e.publish(trip, true)
	c, err = svc.Headline(e.ctx, link.Code)
	if err != nil {
		t.Fatal(err)
	}
	// A public trip's card counts people like its public page does: the owner and collaborators, not viewers.
	if c.Travellers != 1 || c.CostPerPerson == nil || *c.CostPerPerson != 30000 {
		t.Fatalf("public trip showing costs: travellers %d, cost per person %v; want 1 and 30000 like the public page", c.Travellers, c.CostPerPerson)
	}
}

func TestCardHeadlineHasNoIdsOrNames(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, member, trip := cardTrip(e)
	link, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.Headline(e.ctx, link.Code)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(c)
	s := string(raw)
	for _, bad := range []string{trip.String(), owner.String(), member.String(), `"owner`, `"member"`, `"id"`, `"people"`} {
		if strings.Contains(s, bad) {
			t.Fatalf("card JSON leaks %q: %s", bad, s)
		}
	}
}

func TestCardTurnOff(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, member, trip := cardTrip(e)
	first, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.TurnOff(e.ctx, trip, member); err == nil {
		t.Fatal("only the owner can turn the card link off")
	}
	if err := svc.TurnOff(e.ctx, trip, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Headline(e.ctx, first.Code); err == nil {
		t.Fatal("a turned-off card link should be gone")
	} else {
		wantStatus(t, err, 404)
	}
	again, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	if again.Code == first.Code {
		t.Fatal("turning the card on again should give a new code")
	}
}

func TestCardHeadlineHidesUploadedCoverAddress(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, _, trip := cardTrip(e)
	uploaded := "https://ik.imagekit.io/abc/trip-covers/" + owner.String() + "/cover__x.webp"
	if _, err := e.pool.Exec(e.ctx, "UPDATE trips SET cover_image=$1 WHERE id=$2", uploaded, trip); err != nil {
		t.Fatal(err)
	}
	link, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	c, err := svc.Headline(e.ctx, link.Code)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(c)
	if strings.Contains(string(raw), owner.String()) || strings.Contains(string(raw), "imagekit") {
		t.Fatalf("an uploaded cover's address names its uploader: %s", raw)
	}
	if c.Trip.CoverPath == nil || *c.Trip.CoverPath != "/v1/public/cards/"+link.Code+"/cover" {
		t.Fatalf("cover_path = %v", c.Trip.CoverPath)
	}

	// A cover linked from another site names nobody, so it's passed through.
	if _, err := e.pool.Exec(e.ctx, "UPDATE trips SET cover_image='https://example.com/mardi.jpg' WHERE id=$1", trip); err != nil {
		t.Fatal(err)
	}
	c, _ = svc.Headline(e.ctx, link.Code)
	if c.Trip.CoverImage == nil || *c.Trip.CoverImage != "https://example.com/mardi.jpg" || c.Trip.CoverPath != nil {
		t.Fatalf("external cover = %v / %v", c.Trip.CoverImage, c.Trip.CoverPath)
	}
}

func TestCardCoverSource(t *testing.T) {
	got, ok := cardCoverSource(sp("https://ik.imagekit.io/abc/trip-covers/u1/a.webp?tr=w-200"))
	if !ok || got != "https://ik.imagekit.io/abc/trip-covers/u1/a.webp?tr=w-1200,f-jpg" {
		t.Fatalf("got %q %v", got, ok)
	}
	for _, bad := range []string{"https://example.com/a.jpg", "http://ik.imagekit.io/a.jpg", "https://ik.imagekit.io.evil.com/a.jpg", ""} {
		if _, ok := cardCoverSource(sp(bad)); ok {
			t.Errorf("%q must not be fetched", bad)
		}
	}
	if _, ok := cardCoverSource(nil); ok {
		t.Error("no cover, nothing to fetch")
	}
}

func TestCardStopsWhenOwnerIsSuspended(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, _, trip := cardTrip(e)
	link, err := svc.GetOrCreate(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, "UPDATE users SET account_status='suspended' WHERE id=$1", owner); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Headline(e.ctx, link.Code); err == nil {
		t.Fatal("a suspended owner's trip card should stop working")
	} else {
		wantStatus(t, err, 404)
	}
}

func TestCardLinkLookup(t *testing.T) {
	e := newPubEnv(t)
	svc := NewCardService()
	owner, member, trip := cardTrip(e)
	if _, err := svc.Get(e.ctx, trip, owner); err == nil {
		t.Fatal("no card link yet: expected not found")
	} else {
		wantStatus(t, err, 404)
	}
	made, err := svc.GetOrCreate(e.ctx, trip, member)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(e.ctx, trip, owner)
	if err != nil || got.Code != made.Code {
		t.Fatalf("the owner should see the code a member made: %v %v", got, err)
	}
	if _, err := svc.Get(e.ctx, trip, e.user("stranger")); err == nil {
		t.Fatal("someone not on the trip can't look up its card")
	}
}
