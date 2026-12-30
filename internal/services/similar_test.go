package services

import (
	"net/http"
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

func listItem(days int, tripType string, places ...string) types.PublicTripListItem {
	start := d(2026, 3, 1)
	end := start.AddDate(0, 0, days-1)
	it := types.PublicTripListItem{Trip: types.PublicTripSafe{ID: uuid.New(), StartDate: types.DateFromPtr(&start), EndDate: types.DateFromPtr(&end)}, Destinations: places}
	if tripType != "" {
		it.Trip.TripType = &tripType
	}
	return it
}

func TestSimilarity(t *testing.T) {
	src := listItem(5, "trek", "Ghorepani", "Poon Hill")
	cases := []struct {
		name string
		b    types.PublicTripListItem
		want int
	}{
		{"two shared places, same type and length", listItem(5, "trek", " poon hill", "Ghorepani"), 3*2 + 2 + 1},
		{"one shared place", listItem(12, "", "Ghorepani"), 3},
		{"same type and length, no place", listItem(6, "Trek", "Mardi"), 3},
		{"same type only", listItem(12, "trek", "Mardi"), 0},
		{"same length only", listItem(5, "city", "Kathmandu"), 0},
	}
	for _, c := range cases {
		if got := similarity(src, c.b); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestSimilarTrips(t *testing.T) {
	e := newPubEnv(t)
	svc := NewPublicService()
	owner := e.user("owner")
	tag := uuid.NewString()[:8] // keeps these places apart from other tests' trips
	place := func(trip uuid.UUID, names ...string) {
		for i, n := range names {
			e.exec("INSERT INTO trip_destinations (trip_id, name, sort_order) VALUES ($1, $2, $3)", trip, n+tag, i)
		}
	}
	start, end := d(2026, 3, 1), d(2026, 3, 5)
	mk := func(title string, public bool, names ...string) uuid.UUID {
		id := e.trip(owner, title, &start, &end)
		place(id, names...)
		if public {
			e.publish(id, false)
		}
		return id
	}
	src := mk("Source", true, "Ghorepani", "Poon Hill")
	best := mk("Best", true, "Ghorepani", "Poon Hill")
	one := mk("One", true, "Ghorepani")
	mk("Private twin", false, "Ghorepani", "Poon Hill")
	mk("Unrelated", true, "Elsewhere")
	private := mk("Private source", false, "Ghorepani")

	res, err := svc.Similar(e.ctx, src, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []uuid.UUID
	for _, it := range res.Trips {
		if it.Trip.ID == src {
			t.Fatal("suggested itself")
		}
		ids = append(ids, it.Trip.ID)
	}
	if len(ids) < 2 || ids[0] != best || ids[1] != one {
		t.Fatalf("order = %v, want best then one (and nothing private or unrelated)", ids)
	}
	for _, it := range res.Trips {
		if it.Trip.Title == "Private twin" || it.Trip.Title == "Unrelated" {
			t.Fatalf("suggested %q", it.Trip.Title)
		}
	}
	if _, err := svc.Similar(e.ctx, private, nil); statusOf(err) != http.StatusNotFound {
		t.Fatalf("private source: %v", err)
	}
}
