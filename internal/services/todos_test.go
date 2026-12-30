package services

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

func statusOf(err error) int {
	var ae *apperror.Error
	if errors.As(err, &ae) {
		return ae.Status()
	}
	return 0
}

func TestTodos(t *testing.T) {
	e := newPubEnv(t)
	svc := NewTodoService()
	owner, collab, viewer, stranger := e.user("owner"), e.user("collab"), e.user("viewer"), e.user("stranger")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, collab, "collaborator", "accepted")
	e.participant(trip, viewer, "viewer", "accepted")
	due := types.Date(d(2026, 3, 1))

	// Viewers can't add; nobody can give an item to someone off the trip.
	if _, err := svc.Create(e.ctx, trip, viewer, types.TodoInput{Title: "Permits"}); statusOf(err) != http.StatusForbidden {
		t.Fatalf("viewer create: %v", err)
	}
	if _, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: "Permits", AssigneeID: uptr(stranger)}); statusOf(err) != http.StatusUnprocessableEntity {
		t.Fatalf("assign to stranger: %v", err)
	}
	if _, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: "   "}); statusOf(err) != http.StatusUnprocessableEntity {
		t.Fatalf("blank title: %v", err)
	}

	permits, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: " Permits ", AssigneeID: uptr(viewer), DueDate: &due})
	if err != nil {
		t.Fatal(err)
	}
	if permits.Title != "Permits" || permits.Assignee == nil || *permits.Assignee.ID != viewer || permits.DueDate == nil {
		t.Fatalf("created = %+v", permits)
	}
	rows, err := e.q.ListNotifications(e.ctx, models.ListNotificationsParams{UserID: viewer, Lim: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Type != "todo_assigned" || rows[0].Detail == nil || *rows[0].Detail != "Permits" || rows[0].SubjectID == nil || *rows[0].SubjectID != permits.ID {
		t.Fatalf("assignee notifications = %+v", rows)
	}

	jeep, err := svc.Create(e.ctx, trip, collab, types.TodoInput{Title: "Rent a jeep"})
	if err != nil {
		t.Fatal(err)
	}

	// The assignee (a viewer) may tick their own item, not others'.
	if _, err := svc.SetDone(e.ctx, trip, jeep.ID, viewer, true); statusOf(err) != http.StatusForbidden {
		t.Fatalf("viewer ticks someone else's: %v", err)
	}
	got, err := svc.SetDone(e.ctx, trip, permits.ID, viewer, true)
	if err != nil || !got.Done || got.DoneBy == nil || *got.DoneBy != viewer {
		t.Fatalf("assignee ticks own: %+v %v", got, err)
	}

	// Done items sort last.
	list, err := svc.List(e.ctx, trip, viewer)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != jeep.ID || list[1].ID != permits.ID {
		t.Fatalf("order = %v, %v", list[0].Title, list[1].Title)
	}

	// Reassigning tells the new person; editing without a change doesn't.
	if _, err := svc.Update(e.ctx, trip, jeep.ID, owner, types.TodoInput{Title: "Rent a jeep", AssigneeID: uptr(collab)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(e.ctx, trip, jeep.ID, owner, types.TodoInput{Title: "Rent a 4x4 jeep", AssigneeID: uptr(collab)}); err != nil {
		t.Fatal(err)
	}
	if n := len(e.notifAmounts(collab, "todo_assigned")); n != 1 {
		t.Fatalf("collab todo_assigned = %d, want 1", n)
	}
	// Assigning yourself doesn't notify you.
	self, err := svc.Create(e.ctx, trip, collab, types.TodoInput{Title: "Buy snacks", AssigneeID: uptr(collab)})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(e.notifAmounts(collab, "todo_assigned")); n != 1 {
		t.Fatalf("self-assigned notified: %d", n)
	}

	// Collaborators delete only what they added; the owner deletes anything.
	if err := svc.Delete(e.ctx, trip, permits.ID, collab); statusOf(err) != http.StatusForbidden {
		t.Fatalf("collab deletes owner's: %v", err)
	}
	if err := svc.Delete(e.ctx, trip, self.ID, collab); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(e.ctx, trip, jeep.ID, owner); err != nil {
		t.Fatal(err)
	}

	// Other trips' items aren't reachable through this trip.
	other := e.trip(stranger, "Other", nil, nil)
	if _, err := svc.SetDone(e.ctx, other, permits.ID, stranger, false); statusOf(err) != http.StatusNotFound {
		t.Fatalf("cross-trip: %v", err)
	}
	if _, err := svc.List(e.ctx, trip, stranger); statusOf(err) != http.StatusForbidden {
		t.Fatalf("stranger list: %v", err)
	}
}

func TestPushMessageTodo(t *testing.T) {
	trip := uuid.New()
	n := models.GetNotificationForPushRow{ID: uuid.New(), Type: "todo_assigned", TripID: &trip, TripTitle: strp("Mardi"), ActorName: strp("Sita"), Detail: strp("Permits")}
	if got, _ := pushMessage(n); got.Body != "Sita gave you “Permits” for Mardi." || got.URL != "/trips/"+trip.String()+"/todos" {
		t.Errorf("todo_assigned: %+v", got)
	}
}

func TestTodoDueReminder(t *testing.T) {
	e := newPubEnv(t)
	svc := NewTodoService()
	owner, collab := e.user("owner"), e.user("collab")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, collab, "collaborator", "accepted")
	tomorrow := types.Date(localDay(time.Now()).AddDate(0, 0, 1))
	later := types.Date(localDay(time.Now()).AddDate(0, 0, 5))

	due, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: "Permits", AssigneeID: uptr(collab), DueDate: &tomorrow})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: "Later", AssigneeID: uptr(collab), DueDate: &later}); err != nil {
		t.Fatal(err)
	}
	done, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: "Done already", AssigneeID: uptr(collab), DueDate: &tomorrow})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetDone(e.ctx, trip, done.ID, collab, true); err != nil {
		t.Fatal(err)
	}

	rem := NewRemindersService()
	for i := 0; i < 2; i++ { // the second run finds it already sent
		if _, err := rem.Run(e.ctx, noonToday()); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := e.q.ListNotifications(e.ctx, models.ListNotificationsParams{UserID: collab, Lim: 50})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		if r.Type == "todo_due" {
			got = append(got, *r.Detail)
			if r.SubjectID == nil || *r.SubjectID != due.ID {
				t.Errorf("subject = %v", r.SubjectID)
			}
		}
	}
	if len(got) != 1 || got[0] != "Permits" {
		t.Fatalf("todo_due = %v, want one for Permits", got)
	}
}

func TestPushMessageTodoDue(t *testing.T) {
	trip := uuid.New()
	n := models.GetNotificationForPushRow{ID: uuid.New(), Type: "todo_due", TripID: &trip, TripTitle: strp("Mardi"), Detail: strp("Permits")}
	if got, _ := pushMessage(n); got.Body != "“Permits” is due tomorrow for Mardi." || got.URL != "/trips/"+trip.String()+"/todos" {
		t.Errorf("todo_due: %+v", got)
	}
}

// A to-do given to someone who has since left the trip can still be edited, as long as it
// stays with them; handing it to another outsider is still refused.
func TestTodoEditAfterAssigneeLeft(t *testing.T) {
	e := newPubEnv(t)
	svc := NewTodoService()
	owner, gone, stranger := e.user("owner"), e.user("gone"), e.user("stranger")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, gone, "collaborator", "accepted")

	todo, err := svc.Create(e.ctx, trip, owner, types.TodoInput{Title: "Permits", AssigneeID: uptr(gone)})
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`DELETE FROM trip_participants WHERE trip_id = $1 AND user_id = $2`, trip, gone)

	got, err := svc.Update(e.ctx, trip, todo.ID, owner, types.TodoInput{Title: "Permits (both)", AssigneeID: uptr(gone)})
	if err != nil {
		t.Fatalf("edit with unchanged former-member assignee: %v", err)
	}
	if got.Title != "Permits (both)" {
		t.Fatalf("title = %q", got.Title)
	}
	if _, err := svc.Update(e.ctx, trip, todo.ID, owner, types.TodoInput{Title: "Permits", AssigneeID: uptr(stranger)}); statusOf(err) != http.StatusUnprocessableEntity {
		t.Fatalf("reassign to stranger: %v", err)
	}
}
