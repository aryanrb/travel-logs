package services

import "testing"

// The web app hides the "What's new" banner from accounts created after a
// release, so GET /me carries the account's creation time.
func TestMeIncludesCreatedAt(t *testing.T) {
	e := newPubEnv(t)
	u := e.user("asha")
	me, err := NewUserService().Me(e.ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if me.CreatedAt == nil || me.CreatedAt.IsZero() {
		t.Fatalf("CreatedAt = %v, want the account's creation time", me.CreatedAt)
	}
}
