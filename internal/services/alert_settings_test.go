package services

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"travel-service/internal/models"
)

func TestAlertSettings(t *testing.T) {
	e := newPubEnv(t)
	svc := NewAlertSettingsService()
	owner, stranger := e.user("owner"), e.user("stranger")
	trip := e.trip(owner, "Mardi", nil, nil)

	if _, err := svc.SetMutedTypes(e.ctx, owner, []string{"Bad Type"}); statusOf(err) != http.StatusUnprocessableEntity {
		t.Fatalf("bad type: %v", err)
	}
	got, err := svc.SetMutedTypes(e.ctx, owner, []string{"like", "follow", "like"})
	if err != nil || len(got.MutedTypes) != 2 {
		t.Fatalf("set = %+v %v", got, err)
	}
	if got, _ = svc.SetMutedTypes(e.ctx, owner, []string{"comment"}); len(got.MutedTypes) != 1 || got.MutedTypes[0] != "comment" {
		t.Fatalf("replace = %+v", got)
	}
	if _, err := svc.MuteTrip(e.ctx, trip, stranger, true); statusOf(err) != http.StatusForbidden {
		t.Fatalf("stranger mute: %v", err)
	}
	if _, err := svc.MuteTrip(e.ctx, trip, owner, true); err != nil {
		t.Fatal(err)
	}
	if m, _ := svc.TripMuted(e.ctx, trip, owner); !m.Muted {
		t.Fatal("trip not muted")
	}
	if got, _ = svc.Get(e.ctx, owner); len(got.MutedTrips) != 1 || got.MutedTrips[0].ID != trip {
		t.Fatalf("muted trips = %+v", got.MutedTrips)
	}

	q := e.q
	check := func(typ string, onTrip, want bool) {
		t.Helper()
		p := models.PushMutedParams{UserID: owner, Type: typ}
		if onTrip {
			p.TripID = &trip
		}
		m, err := q.PushMuted(e.ctx, p)
		if err != nil || m != want {
			t.Errorf("PushMuted(%s, onTrip=%v) = %v %v, want %v", typ, onTrip, m, err, want)
		}
	}
	check("comment", false, true) // muted type
	check("rsvp", false, false)   // not muted, no trip
	check("rsvp", true, true)     // muted trip
	if _, err := svc.MuteTrip(e.ctx, trip, owner, false); err != nil {
		t.Fatal(err)
	}
	check("rsvp", true, false)
}

// A muted type's notification is still recorded in the app but never sent to the phone.
func TestMutedTypeSkipsPush(t *testing.T) {
	e := newPubEnv(t)
	withPushConfig(t)
	var hits int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	pushHTTPClient = srv.Client()
	owner, fan := e.user("owner"), e.user("fan")
	n, err := e.q.InsertNotification(e.ctx, models.InsertNotificationParams{UserID: owner, Type: "follow", ActorID: &fan})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewAlertSettingsService().SetMutedTypes(e.ctx, owner, []string{"follow"}); err != nil {
		t.Fatal(err)
	}
	e.exec("INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth) VALUES ($1, $2, 'BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM', 'tBHItJI5svbpez7KI4CCXg')", owner, srv.URL+"/x")
	sendPush(e.ctx, e.q, n.ID)
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("muted type was pushed")
	}
	// Unmuted, the same notification does go out, so the check above isn't passing by accident.
	if _, err := NewAlertSettingsService().SetMutedTypes(e.ctx, owner, nil); err != nil {
		t.Fatal(err)
	}
	sendPush(e.ctx, e.q, n.ID)
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("unmuted push hits = %d, want 1", hits)
	}
}
