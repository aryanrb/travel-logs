package services

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

// post sends a message as user and fails the test on error.
func (e *pubEnv) chatPost(svc *ChatService, trip, user uuid.UUID, body string) *types.ChatMessage {
	e.t.Helper()
	m, err := svc.Post(e.ctx, trip, user, types.ChatPostInput{Body: body})
	if err != nil {
		e.t.Fatalf("post %q: %v", body, err)
	}
	return m
}

func textOnly(ms []types.ChatMessage) []types.ChatMessage {
	var out []types.ChatMessage
	for _, m := range ms {
		if m.Kind == "text" {
			out = append(out, m)
		}
	}
	return out
}

// Everyone on the trip, viewers included, can read and post; outsiders and removed people can't.
func TestChatAccess(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner, collab, viewer, outsider, gone := e.user("owner"), e.user("collab"), e.user("viewer"), e.user("outsider"), e.user("gone")
	trip := e.trip(owner, "Chat", nil, nil)
	e.participant(trip, collab, RoleCollaborator, "accepted")
	e.participant(trip, viewer, RoleViewer, "accepted")
	e.participant(trip, gone, RoleViewer, "revoked")

	for _, u := range []uuid.UUID{owner, collab, viewer} {
		if _, err := svc.Post(e.ctx, trip, u, types.ChatPostInput{Body: "hi"}); err != nil {
			t.Fatalf("member should post: %v", err)
		}
		if _, err := svc.List(e.ctx, trip, u, nil, nil); err != nil {
			t.Fatalf("member should read: %v", err)
		}
	}
	for _, u := range []uuid.UUID{outsider, gone} {
		_, err := svc.Post(e.ctx, trip, u, types.ChatPostInput{Body: "hi"})
		wantStatus(t, err, 403)
		_, err = svc.List(e.ctx, trip, u, nil, nil)
		wantStatus(t, err, 403)
	}
}

func TestChatPostValidation(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner := e.user("owner")
	trip := e.trip(owner, "Chat", nil, nil)

	_, err := svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "   "})
	wantStatus(t, err, 422)
	_, err = svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: strings.Repeat("a", 2001)})
	wantStatus(t, err, 422)
	e.chatPost(svc, trip, owner, strings.Repeat("a", 2000))
	if m := e.chatPost(svc, trip, owner, "  hi  "); m.Body != "hi" {
		t.Fatalf("body should be trimmed: %q", m.Body)
	}
}

func TestChatPostIdempotent(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner := e.user("owner")
	trip := e.trip(owner, "Chat", nil, nil)
	cid := uuid.New()

	a, err := svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "once", ClientID: &cid})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	b, err := svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "once", ClientID: &cid})
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if a.ID != b.ID {
		t.Fatalf("retry made a second message: %s vs %s", a.ID, b.ID)
	}
	page, _ := svc.List(e.ctx, trip, owner, nil, nil)
	if n := len(textOnly(page.Messages)); n != 1 {
		t.Fatalf("want 1 message, got %d", n)
	}
}

func TestChatArchived(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner := e.user("owner")
	trip := e.trip(owner, "Chat", nil, nil)
	if _, err := e.pool.Exec(e.ctx, "UPDATE trips SET archived_at = now() WHERE id = $1", trip); err != nil {
		t.Fatalf("archive: %v", err)
	}
	_, err := svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "hi"})
	wantStatus(t, err, 403)
	if _, err := svc.List(e.ctx, trip, owner, nil, nil); err != nil {
		t.Fatalf("archived chat should still read: %v", err)
	}
}

func TestChatPollAndPaging(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner := e.user("owner")
	trip := e.trip(owner, "Chat", nil, nil) // owner only: no joined lines in the counts

	for i := 0; i < 60; i++ {
		e.chatPost(svc, trip, owner, "m")
	}
	latest, err := svc.List(e.ctx, trip, owner, nil, nil)
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if len(latest.Messages) != 50 || !latest.HasMore {
		t.Fatalf("want 50 with more, got %d more=%v", len(latest.Messages), latest.HasMore)
	}
	for i := 1; i < len(latest.Messages); i++ {
		if latest.Messages[i].Seq <= latest.Messages[i-1].Seq {
			t.Fatalf("not oldest-first at %d", i)
		}
	}
	first, last := latest.Messages[0], latest.Messages[49]
	older, _ := svc.List(e.ctx, trip, owner, nil, i64p(first.Seq))
	if len(older.Messages) != 10 || older.HasMore {
		t.Fatalf("want 10 older, no more; got %d more=%v", len(older.Messages), older.HasMore)
	}
	poll, _ := svc.List(e.ctx, trip, owner, i64p(last.Seq), nil)
	if len(poll.Messages) != 0 {
		t.Fatalf("nothing new yet, got %d", len(poll.Messages))
	}
	e.chatPost(svc, trip, owner, "new")
	poll, _ = svc.List(e.ctx, trip, owner, i64p(last.Seq), nil)
	if len(poll.Messages) != 1 || poll.Messages[0].Body != "new" {
		t.Fatalf("poll should return the new one: %+v", poll.Messages)
	}
	_, err = svc.List(e.ctx, trip, owner, i64p(1), i64p(2))
	wantStatus(t, err, 422)
}

func TestChatDelete(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner, collab := e.user("owner"), e.user("collab")
	trip := e.trip(owner, "Chat", nil, nil)
	e.participant(trip, collab, RoleCollaborator, "accepted")

	ownerMsg := e.chatPost(svc, trip, owner, "owner's")
	collabMsg := e.chatPost(svc, trip, collab, "collab's")
	mine := e.chatPost(svc, trip, collab, "mine")

	wantStatus(t, svc.Delete(e.ctx, trip, ownerMsg.ID, collab), 403)
	before := mine.Seq
	if err := svc.Delete(e.ctx, trip, mine.ID, collab); err != nil {
		t.Fatalf("author delete: %v", err)
	}
	if err := svc.Delete(e.ctx, trip, collabMsg.ID, owner); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	poll, _ := svc.List(e.ctx, trip, owner, i64p(before), nil)
	var tomb *types.ChatMessage
	for i := range poll.Messages {
		if poll.Messages[i].ID == mine.ID {
			tomb = &poll.Messages[i]
		}
	}
	if tomb == nil || !tomb.Deleted || tomb.Body != "" || tomb.Seq <= before {
		t.Fatalf("poll should carry a tombstone with a new seq: %+v", tomb)
	}
	latest, _ := svc.List(e.ctx, trip, owner, nil, nil)
	for _, m := range latest.Messages {
		if m.ID == mine.ID || m.ID == collabMsg.ID {
			t.Fatalf("deleted message still listed")
		}
	}
	wantStatus(t, svc.Delete(e.ctx, trip, mine.ID, collab), 404)
}

func TestChatWrittenAt(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner := e.user("owner")
	trip := e.trip(owner, "Chat", nil, nil)
	at := func(d time.Duration) *time.Time { v := time.Now().Add(d); return &v }

	m, _ := svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "a", WrittenAt: at(-time.Hour)})
	if m.WrittenAt == nil {
		t.Fatalf("an hour ago should be kept")
	}
	m, _ = svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "b", WrittenAt: at(-30 * 24 * time.Hour)})
	if m.WrittenAt != nil {
		t.Fatalf("a month ago should be dropped")
	}
	m, _ = svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "c", WrittenAt: at(time.Hour)})
	if m.WrittenAt != nil {
		t.Fatalf("the future should be dropped")
	}
}

func TestChatJoinedLeft(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner, u := e.user("owner"), e.user("ram")
	trip := e.trip(owner, "Chat", nil, nil)

	kinds := func() []string {
		page, err := svc.List(e.ctx, trip, owner, nil, nil)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		var ks []string
		for _, m := range page.Messages {
			ks = append(ks, m.Kind+":"+m.User.Name)
		}
		return ks
	}
	e.participant(trip, u, RoleViewer, "accepted")
	if got := kinds(); len(got) != 1 || got[0] != "joined:ram" {
		t.Fatalf("want joined line, got %v", got)
	}
	if _, err := e.pool.Exec(e.ctx, "UPDATE trip_participants SET role='collaborator' WHERE trip_id=$1 AND user_id=$2", trip, u); err != nil {
		t.Fatalf("role: %v", err)
	}
	if got := kinds(); len(got) != 1 {
		t.Fatalf("a role change shouldn't add a line: %v", got)
	}
	if _, err := e.pool.Exec(e.ctx, "UPDATE trip_participants SET status='revoked' WHERE trip_id=$1 AND user_id=$2", trip, u); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if got := kinds(); len(got) != 2 || got[1] != "left:ram" {
		t.Fatalf("want left line, got %v", got)
	}
}

func TestChatUnread(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner, collab := e.user("owner"), e.user("collab")
	trip := e.trip(owner, "Chat", nil, nil)
	e.participant(trip, collab, RoleCollaborator, "accepted") // joined line: never unread

	unread := func(u uuid.UUID) int {
		n, err := svc.Unread(e.ctx, trip, u)
		if err != nil {
			t.Fatalf("unread: %v", err)
		}
		return n
	}
	e.chatPost(svc, trip, owner, "1")
	second := e.chatPost(svc, trip, owner, "2")
	third := e.chatPost(svc, trip, owner, "3")
	e.chatPost(svc, trip, collab, "mine")
	if n := unread(collab); n != 3 {
		t.Fatalf("want 3 unread, got %d", n)
	}
	if err := svc.MarkRead(e.ctx, trip, collab, second.Seq); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if n := unread(collab); n != 1 {
		t.Fatalf("want 1 unread, got %d", n)
	}
	_ = svc.MarkRead(e.ctx, trip, collab, 1)
	if n := unread(collab); n != 1 {
		t.Fatalf("reading can't go backwards, got %d", n)
	}
	if err := svc.Delete(e.ctx, trip, third.ID, owner); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := unread(collab); n != 0 {
		t.Fatalf("a deleted message isn't unread, got %d", n)
	}
	if n := unread(owner); n != 1 {
		t.Fatalf("owner has collab's one message unread, got %d", n)
	}
}

// The trip detail carries how many chat messages you haven't read.
func TestTripDetailChatUnread(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner, collab := e.user("owner"), e.user("collab")
	trip := e.trip(owner, "Chat", nil, nil)
	e.participant(trip, collab, RoleCollaborator, "accepted")
	e.chatPost(svc, trip, owner, "1")
	e.chatPost(svc, trip, owner, "2")

	d, err := NewTripService().Get(e.ctx, trip, collab)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if d.ChatUnread != 2 {
		t.Fatalf("collab unread = %d, want 2", d.ChatUnread)
	}
	d, _ = NewTripService().Get(e.ctx, trip, owner)
	if d.ChatUnread != 0 {
		t.Fatalf("owner unread = %d, want 0", d.ChatUnread)
	}
}

// Within a trip, messages become visible in seq order: a poll that has moved past a seq never
// misses a message that was still being saved with a lower one.
func TestChatSeqFollowsCommitOrder(t *testing.T) {
	e := newPubEnv(t)
	svc := NewChatService()
	owner := e.user("owner")
	trip := e.trip(owner, "Race", nil, nil)
	uid := owner

	tx1, err := e.pool.Begin(e.ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx1.Rollback(e.ctx)
	if _, err := models.New(tx1).InsertChatMessage(e.ctx, models.InsertChatMessageParams{TripID: trip, UserID: &uid, Body: "slow"}); err != nil {
		t.Fatalf("tx1 insert: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := svc.Post(e.ctx, trip, owner, types.ChatPostInput{Body: "fast"})
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)

	seen := map[string]bool{}
	var after int64
	poll := func() {
		page, err := svc.List(e.ctx, trip, owner, &after, nil)
		if err != nil {
			t.Fatalf("poll: %v", err)
		}
		for _, m := range page.Messages {
			seen[m.Body] = true
			if m.Seq > after {
				after = m.Seq
			}
		}
	}
	poll() // while tx1 is still open
	if err := tx1.Commit(e.ctx); err != nil {
		t.Fatalf("tx1 commit: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("fast post: %v", err)
	}
	poll()
	if !seen["slow"] || !seen["fast"] {
		t.Fatalf("a poll missed a message: %v", seen)
	}
}
