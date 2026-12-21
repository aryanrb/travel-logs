package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	"travel-service/internal/models"
	"travel-service/internal/types"
)

func TestLoginRefusesSuspended(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	email := "susp-" + uuid.NewString() + "@test.local"
	res, err := svc.Register(e.ctx, types.RegisterInput{Email: email, Password: "password123", Name: "Susp"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	id := res.User.ID
	e.users = append(e.users, id)

	now := time.Now()
	if err := e.q.SetUserSuspended(e.ctx, models.SetUserSuspendedParams{SuspendedAt: &now, ID: id}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Login(e.ctx, types.LoginInput{Email: email, Password: "password123"})
	wantStatus(t, err, http.StatusForbidden)
	if err.Error() != "This account has been suspended." {
		t.Fatalf("message = %q", err.Error())
	}

	if err := e.q.SetUserSuspended(e.ctx, models.SetUserSuspendedParams{SuspendedAt: nil, ID: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Login(e.ctx, types.LoginInput{Email: email, Password: "password123"}); err != nil {
		t.Fatalf("login after unsuspend: %v", err)
	}
}

// runMW sends a request bearing a token for id through the given middlewares.
func runMW(t *testing.T, id uuid.UUID, mws ...echo.MiddlewareFunc) (ran bool, err error) {
	t.Helper()
	tok, terr := auth.GenerateToken(id)
	if terr != nil {
		t.Fatal(terr)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	c := echo.New().NewContext(req, httptest.NewRecorder())
	h := echo.HandlerFunc(func(echo.Context) error { ran = true; return nil })
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	err = h(c)
	return
}

func TestSuspendedTokenRefused(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	id := e.user("tok")
	active := auth.RequireActiveUser(svc.Status)

	if ran, err := runMW(t, id, auth.Middleware, active); err != nil || !ran {
		t.Fatalf("active user: ran=%v err=%v", ran, err)
	}
	now := time.Now()
	if err := e.q.SetUserSuspended(e.ctx, models.SetUserSuspendedParams{SuspendedAt: &now, ID: id}); err != nil {
		t.Fatal(err)
	}
	ran, err := runMW(t, id, auth.Middleware, active)
	if ran {
		t.Fatal("handler ran for suspended user")
	}
	wantStatus(t, err, http.StatusUnauthorized)

	// A token for a user that does not exist is also refused.
	_, err = runMW(t, uuid.New(), auth.Middleware, active)
	wantStatus(t, err, http.StatusUnauthorized)
}

func TestRequireModerator(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	id := e.user("mod")
	mod := auth.RequireModerator(svc.Status)

	ran, err := runMW(t, id, auth.Middleware, mod)
	if ran {
		t.Fatal("handler ran for non-moderator")
	}
	wantStatus(t, err, http.StatusForbidden)
	if err.Error() != "Moderators only." {
		t.Fatalf("message = %q", err.Error())
	}

	if _, err := e.pool.Exec(context.Background(), "UPDATE users SET is_moderator = true WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if ran, err := runMW(t, id, auth.Middleware, mod); err != nil || !ran {
		t.Fatalf("moderator: ran=%v err=%v", ran, err)
	}
}
