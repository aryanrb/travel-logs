package services

import (
	"net/http"
	"testing"
)

func TestPublicMemberName(t *testing.T) {
	for _, c := range []struct {
		name   string
		hidden bool
		want   string
	}{
		{"Sita Kumari Rai", false, "Sita"}, {"  Ram ", false, "Ram"}, {"Sita Rai", true, "A traveller"}, {"", false, "A traveller"},
	} {
		if got := publicMemberName(c.name, c.hidden); got != c.want {
			t.Errorf("publicMemberName(%q, %v) = %q, want %q", c.name, c.hidden, got, c.want)
		}
	}
}

func TestPublicNames(t *testing.T) {
	e := newPubEnv(t)
	svc := NewPublicService()
	owner := e.user("Ram Bahadur")
	sita, hari := e.user("Sita Kumari Rai"), e.user("Hari Gurung")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, sita, "collaborator", "accepted")
	e.participant(trip, hari, "collaborator", "accepted")
	e.publish(trip, false)

	if _, err := svc.SetPublicName(e.ctx, trip, owner, true); statusOf(err) != http.StatusUnprocessableEntity {
		t.Fatalf("organiser hiding: %v", err)
	}
	if _, err := svc.SetPublicName(e.ctx, trip, hari, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.PublicName(e.ctx, trip, hari); !got.Hidden {
		t.Fatal("hari's choice not saved")
	}
	detail, err := svc.GetTrip(e.ctx, trip, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, p := range detail.People {
		names[p.Name] = true
	}
	ownerName := detail.People[0].Name
	if !names["Sita"] || !names["A traveller"] || names["Sita Kumari Rai"] || names["Hari Gurung"] {
		t.Fatalf("public names = %v", names)
	}
	if detail.People[0].Role != "owner" || ownerName == "A traveller" {
		t.Fatalf("organiser shown as %q", ownerName)
	}
}
