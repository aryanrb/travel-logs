package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	"travel-service/internal/models"
	"travel-service/internal/types"
)

func TestLoginRefusesBanned(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	email := "ban-" + uuid.NewString() + "@test.local"
	res, err := svc.Register(e.ctx, types.RegisterInput{Email: email, Password: "password123", Name: "Ban"})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	id := res.User.ID
	e.users = append(e.users, id)
	login := func() error {
		_, err := svc.Login(e.ctx, types.LoginInput{Email: email, Password: "password123"})
		return err
	}
	set := func(st string) {
		if err := e.q.SetUserRestriction(e.ctx, models.SetUserRestrictionParams{AccountStatus: st, ID: id}); err != nil {
			t.Fatal(err)
		}
	}

	set("banned")
	err = login()
	wantStatus(t, err, http.StatusForbidden)
	if err.Error() != "This account has been banned." {
		t.Fatalf("message = %q", err.Error())
	}
	set("suspended")
	if err := login(); err != nil {
		t.Fatalf("suspended login: %v", err)
	}
	set("active")
	if err := login(); err != nil {
		t.Fatalf("active login: %v", err)
	}
}

// runMW sends a GET request bearing a token for id through the given middlewares.
func runMW(t *testing.T, id uuid.UUID, mws ...echo.MiddlewareFunc) (ran bool, err error) {
	t.Helper()
	return runRoute(t, id, http.MethodGet, "/x", "/x", mws...)
}

// runRoute registers a real route (so c.Path() is the template) and sends a
// request to url bearing a token for id through the middlewares.
func runRoute(t *testing.T, id uuid.UUID, method, template, url string, mws ...echo.MiddlewareFunc) (ran bool, err error) {
	t.Helper()
	tok, terr := auth.GenerateToken(id)
	if terr != nil {
		t.Fatal(terr)
	}
	e := echo.New()
	e.Add(method, template, func(echo.Context) error { ran = true; return nil }, mws...)
	req := httptest.NewRequest(method, url, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	e.HTTPErrorHandler = func(herr error, _ echo.Context) { err = herr }
	e.ServeHTTP(httptest.NewRecorder(), req)
	return
}

func setStatus(t *testing.T, e *pubEnv, id uuid.UUID, st string) {
	t.Helper()
	if err := e.q.SetUserRestriction(e.ctx, models.SetUserRestrictionParams{AccountStatus: st, ID: id}); err != nil {
		t.Fatal(err)
	}
}

func TestBannedTokenRefused(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	id := e.user("tok")
	active := auth.RequireActiveUser(svc.Status, nil)

	if ran, err := runMW(t, id, auth.Middleware, active); err != nil || !ran {
		t.Fatalf("active user: ran=%v err=%v", ran, err)
	}
	setStatus(t, e, id, "banned")
	ran, err := runMW(t, id, auth.Middleware, active)
	if ran {
		t.Fatal("handler ran for banned user")
	}
	wantStatus(t, err, http.StatusUnauthorized)
	if err.Error() != "This account has been banned." {
		t.Fatalf("message = %q", err.Error())
	}

	// A token for a user that does not exist is also refused.
	_, err = runMW(t, uuid.New(), auth.Middleware, active)
	wantStatus(t, err, http.StatusUnauthorized)
}

func TestSuspendedReadOnly(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	id := e.user("susp")
	setStatus(t, e, id, "suspended")
	active := auth.RequireActiveUser(svc.Status, map[string]bool{})

	for _, m := range []string{http.MethodGet, http.MethodHead} {
		if ran, err := runRoute(t, id, m, "/things/:id", "/things/1", auth.Middleware, active); err != nil || !ran {
			t.Fatalf("%s: ran=%v err=%v", m, ran, err)
		}
	}
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		ran, err := runRoute(t, id, m, "/things/:id", "/things/1", auth.Middleware, active)
		if ran {
			t.Fatalf("%s ran for suspended user", m)
		}
		wantStatus(t, err, http.StatusForbidden)
		if err.Error() != "Your account is suspended." {
			t.Fatalf("message = %q", err.Error())
		}
	}
}

func TestSuspendedCanSettle(t *testing.T) {
	e := newPubEnv(t)
	svc := NewUserService()
	id := e.user("settle")
	setStatus(t, e, id, "suspended")
	allow := map[string]bool{"POST /v1/trips/:id/settlements": true}
	active := auth.RequireActiveUser(svc.Status, allow)

	if ran, err := runRoute(t, id, http.MethodPost, "/v1/trips/:id/settlements", "/v1/trips/abc/settlements", auth.Middleware, active); err != nil || !ran {
		t.Fatalf("settle: ran=%v err=%v", ran, err)
	}
	// Same template, different method is not allowed.
	ran, err := runRoute(t, id, http.MethodPut, "/v1/trips/:id/settlements", "/v1/trips/abc/settlements", auth.Middleware, active)
	if ran {
		t.Fatal("PUT ran for suspended user")
	}
	wantStatus(t, err, http.StatusForbidden)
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

func (e *pubEnv) report(reporter uuid.UUID, typ string, subject uuid.UUID) uuid.UUID {
	e.t.Helper()
	r, err := e.q.InsertReport(e.ctx, models.InsertReportParams{
		ReporterID: reporter, SubjectType: typ, SubjectID: subject, Reason: "spam",
	})
	if err != nil {
		e.t.Fatalf("insert report: %v", err)
	}
	return r.ID
}

func findReport(rs []types.ModReport, id uuid.UUID) *types.ModReport {
	for i := range rs {
		if rs[i].ID == id {
			return &rs[i]
		}
	}
	return nil
}

func TestListReportsWithSubjects(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	reporter := e.user("Rita")
	owner := e.user("Owner")
	trip := e.trip(owner, "Annapurna", nil, nil)
	e.publish(trip, false)
	cm, err := e.q.InsertComment(e.ctx, models.InsertCommentParams{TripID: trip, AuthorID: owner, Body: "buy now"})
	if err != nil {
		t.Fatal(err)
	}
	rt := e.report(reporter, "trip", trip)
	rc := e.report(reporter, "comment", cm.ID)
	ru := e.report(reporter, "user", owner)

	rs, err := svc.ListReports(e.ctx, "open")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{rt, rc, ru} {
		r := findReport(rs, id)
		if r == nil {
			t.Fatalf("report %s missing", id)
		}
		if r.Reporter.Name != "Rita" || r.Subject == nil || r.Subject.Person == nil || r.Subject.Person.ID != owner {
			t.Fatalf("bad report %+v", r)
		}
		if r.HandledBy != nil {
			t.Fatal("open report has HandledBy")
		}
	}
	if s := findReport(rs, rt).Subject; s.Title == nil || *s.Title != "Annapurna" || s.IsPublic == nil || !*s.IsPublic {
		t.Fatalf("trip subject %+v", s)
	}
	if s := findReport(rs, rc).Subject; s.Body == nil || *s.Body != "buy now" || s.TripID == nil || *s.TripID != trip {
		t.Fatalf("comment subject %+v", s)
	}

	_, err = svc.ListReports(e.ctx, "bogus")
	wantStatus(t, err, http.StatusUnprocessableEntity)
}

func TestListReportsMissingSubject(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	reporter := e.user("Rita")
	owner := e.user("Owner")
	trip := e.trip(owner, "T", nil, nil)
	cm, err := e.q.InsertComment(e.ctx, models.InsertCommentParams{TripID: trip, AuthorID: owner, Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	rid := e.report(reporter, "comment", cm.ID)
	if _, err := e.pool.Exec(e.ctx, "DELETE FROM comments WHERE id=$1", cm.ID); err != nil {
		t.Fatal(err)
	}
	rs, err := svc.ListReports(e.ctx, "open")
	if err != nil {
		t.Fatal(err)
	}
	r := findReport(rs, rid)
	if r == nil || r.Subject != nil {
		t.Fatalf("want report with nil subject, got %+v", r)
	}
	if err := svc.Resolve(e.ctx, reporter, rid, types.ResolveReportInput{Status: "dismissed"}); err != nil {
		t.Fatalf("resolve: %v", err)
	}
}

func TestResolveClosedReport(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	reporter := e.user("Rita")
	m1 := e.user("M1")
	m2 := e.user("M2")
	target := e.user("Target")
	closed := e.report(reporter, "user", target)
	open := e.report(reporter, "user", target)

	if err := svc.Resolve(e.ctx, m1, closed, types.ResolveReportInput{Status: "dismissed"}); err != nil {
		t.Fatal(err)
	}
	err := svc.Resolve(e.ctx, m2, closed, types.ResolveReportInput{Status: "dismissed"})
	wantStatus(t, err, http.StatusConflict)
	if err.Error() != "This report was already handled." {
		t.Fatalf("message = %q", err.Error())
	}
	wantStatus(t, svc.Resolve(e.ctx, m1, open, types.ResolveReportInput{Status: "actioned"}), http.StatusUnprocessableEntity)
	wantStatus(t, svc.Resolve(e.ctx, m1, uuid.New(), types.ResolveReportInput{Status: "dismissed"}), http.StatusNotFound)

	rs, err := svc.ListReports(e.ctx, "closed")
	if err != nil {
		t.Fatal(err)
	}
	r := findReport(rs, closed)
	if r == nil || r.Status != "dismissed" || r.HandledBy == nil || r.HandledBy.ID != m1 || r.HandledAt == nil {
		t.Fatalf("closed report %+v", r)
	}
	if findReport(rs, open) != nil {
		t.Fatal("open report in closed list")
	}
	ro, err := svc.ListReports(e.ctx, "open")
	if err != nil {
		t.Fatal(err)
	}
	if r := findReport(ro, open); r == nil || r.HandledBy != nil {
		t.Fatalf("open report %+v", r)
	}
}
