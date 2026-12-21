package services

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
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

func (e *pubEnv) makeMod(name string) uuid.UUID {
	e.t.Helper()
	id := e.user(name)
	if _, err := e.pool.Exec(e.ctx, "UPDATE users SET is_moderator = true WHERE id=$1", id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func reportStatus(t *testing.T, e *pubEnv, id uuid.UUID) models.Report {
	t.Helper()
	r, err := e.q.GetReport(e.ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func httpCode(err error) int {
	var ae *apperror.Error
	if errors.As(err, &ae) {
		return ae.Status()
	}
	return 0
}

func TestUnpublishTripActionsReports(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	owner := e.user("Owner")
	rep := e.user("Rita")
	trip := e.trip(owner, "T", nil, nil)
	e.publish(trip, false)
	rid := e.report(rep, "trip", trip)
	if err := svc.UnpublishTrip(e.ctx, mod, trip); err != nil {
		t.Fatal(err)
	}
	tr, _ := e.q.GetTrip(e.ctx, trip)
	if tr.IsPublic {
		t.Fatal("still public")
	}
	r := reportStatus(t, e, rid)
	if r.Status != "actioned" || r.HandledBy == nil || *r.HandledBy != mod {
		t.Fatalf("report %+v", r)
	}
	if httpCode(svc.UnpublishTrip(e.ctx, mod, uuid.New())) != 404 {
		t.Fatal("want 404")
	}
}

func TestDeleteCommentActionsReports(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	owner := e.user("Owner")
	rep := e.user("Rita")
	trip := e.trip(owner, "T", nil, nil)
	cm, err := e.q.InsertComment(e.ctx, models.InsertCommentParams{TripID: trip, AuthorID: owner, Body: "x"})
	if err != nil {
		t.Fatal(err)
	}
	rid := e.report(rep, "comment", cm.ID)
	if err := svc.DeleteComment(e.ctx, mod, cm.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.GetComment(e.ctx, cm.ID); err == nil {
		t.Fatal("comment still there")
	}
	r := reportStatus(t, e, rid)
	if r.Status != "actioned" || r.HandledBy == nil || *r.HandledBy != mod {
		t.Fatalf("report %+v", r)
	}
	if httpCode(svc.DeleteComment(e.ctx, mod, cm.ID)) != 404 {
		t.Fatal("want 404")
	}
}

func TestSuspendLiftHistory(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mody")
	u := e.user("Bad")
	rep := e.user("Rita")
	rid := e.report(rep, "user", u)
	note := "twice"
	if err := svc.Suspend(e.ctx, mod, u, types.RestrictInput{Reason: "spam", Note: &note}); err != nil {
		t.Fatal(err)
	}
	us, _ := e.q.GetUserByID(e.ctx, u)
	if us.AccountStatus != "suspended" || us.RestrictedAt == nil || us.RestrictedBy == nil || *us.RestrictedBy != mod ||
		us.RestrictionReason == nil || *us.RestrictionReason != "spam" || us.RestrictionNote == nil {
		t.Fatalf("user %+v", us)
	}
	if reportStatus(t, e, rid).Status != "actioned" {
		t.Fatal("report not actioned")
	}
	if err := svc.Lift(e.ctx, mod, u); err != nil {
		t.Fatal(err)
	}
	us, _ = e.q.GetUserByID(e.ctx, u)
	if us.AccountStatus != "active" || us.RestrictedAt != nil || us.RestrictionReason != nil || us.RestrictionNote != nil || us.RestrictedBy != nil {
		t.Fatalf("user %+v", us)
	}
	h, err := svc.History(e.ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || h[0].Action != "lifted" || h[1].Action != "suspended" {
		t.Fatalf("history %+v", h)
	}
	if h[1].Moderator == nil || h[1].Moderator.Name != "Mody" || h[1].Reason == nil || *h[1].Reason != "spam" {
		t.Fatalf("suspended row %+v", h[1])
	}
	if httpCode(svc.Lift(e.ctx, mod, u)) != 409 {
		t.Fatal("lift active want 409")
	}
}

func TestBanReplacesSuspension(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	u := e.user("Bad")
	in := types.RestrictInput{Reason: "harassment"}
	if err := svc.Suspend(e.ctx, mod, u, in); err != nil {
		t.Fatal(err)
	}
	ap, err := e.q.InsertAppeal(e.ctx, models.InsertAppealParams{UserID: u, Body: "sorry"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Ban(e.ctx, mod, u, in); err != nil {
		t.Fatal(err)
	}
	us, _ := e.q.GetUserByID(e.ctx, u)
	if us.AccountStatus != "banned" {
		t.Fatalf("status %s", us.AccountStatus)
	}
	a, _ := e.q.GetAppeal(e.ctx, ap.ID)
	if a.Status != "closed" || a.HandledBy == nil || *a.HandledBy != mod {
		t.Fatalf("appeal %+v", a)
	}
	err = svc.Suspend(e.ctx, mod, u, in)
	if httpCode(err) != 409 {
		t.Fatalf("suspend banned: %v", err)
	}
	if httpCode(svc.Ban(e.ctx, mod, u, in)) != 409 {
		t.Fatal("ban banned want 409")
	}
	if httpCode(svc.Lift(e.ctx, mod, u)) != 409 {
		t.Fatal("lift banned want 409")
	}
	if err := svc.Unban(e.ctx, mod, u); err != nil {
		t.Fatal(err)
	}
	us, _ = e.q.GetUserByID(e.ctx, u)
	if us.AccountStatus != "active" {
		t.Fatalf("status %s", us.AccountStatus)
	}
	if httpCode(svc.Unban(e.ctx, mod, u)) != 409 {
		t.Fatal("unban active want 409")
	}
	h, _ := svc.History(e.ctx, u)
	if len(h) != 3 || h[0].Action != "unbanned" || h[1].Action != "banned" || h[2].Action != "suspended" {
		t.Fatalf("history %+v", h)
	}
}

func TestLiftAcceptsAppeal(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	u := e.user("Bad")
	if err := svc.Suspend(e.ctx, mod, u, types.RestrictInput{Reason: "other"}); err != nil {
		t.Fatal(err)
	}
	ap, _ := e.q.InsertAppeal(e.ctx, models.InsertAppealParams{UserID: u, Body: "please"})
	if err := svc.Lift(e.ctx, mod, u); err != nil {
		t.Fatal(err)
	}
	a, _ := e.q.GetAppeal(e.ctx, ap.ID)
	if a.Status != "accepted" || a.HandledBy == nil || *a.HandledBy != mod || a.HandledAt == nil {
		t.Fatalf("appeal %+v", a)
	}
	h, _ := svc.History(e.ctx, u)
	if len(h) != 2 || h[0].Action != "appeal_accepted" {
		t.Fatalf("history %+v", h)
	}
}

func TestCannotRestrictModerator(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	other := e.makeMod("Other")
	in := types.RestrictInput{Reason: "spam"}
	for _, target := range []uuid.UUID{mod, other} {
		for name, err := range map[string]error{
			"suspend": svc.Suspend(e.ctx, mod, target, in),
			"ban":     svc.Ban(e.ctx, mod, target, in),
		} {
			if httpCode(err) != 422 {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
}

func TestRestrictValidation(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	u := e.user("Bad")
	if httpCode(svc.Suspend(e.ctx, mod, u, types.RestrictInput{Reason: "rude"})) != 422 {
		t.Fatal("bad reason want 422")
	}
	long := strings.Repeat("a", 501)
	if httpCode(svc.Ban(e.ctx, mod, u, types.RestrictInput{Reason: "spam", Note: &long})) != 422 {
		t.Fatal("long note want 422")
	}
	if httpCode(svc.Suspend(e.ctx, mod, uuid.New(), types.RestrictInput{Reason: "spam"})) != 404 {
		t.Fatal("missing user want 404")
	}
}

func TestResuspendKeepsAppealState(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	mod := e.makeMod("Mod")
	u := e.user("Bad")
	if err := svc.Suspend(e.ctx, mod, u, types.RestrictInput{Reason: "spam"}); err != nil {
		t.Fatal(err)
	}
	before, _ := e.q.GetUserByID(e.ctx, u)
	ap, err := e.q.InsertAppeal(e.ctx, models.InsertAppealParams{UserID: u, Body: "sorry"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, "UPDATE appeals SET status='rejected', handled_at = now() - interval '1 day' WHERE id=$1", ap.ID); err != nil {
		t.Fatal(err)
	}
	pending, err := e.q.InsertAppeal(e.ctx, models.InsertAppealParams{UserID: u, Body: "again"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Suspend(e.ctx, mod, u, types.RestrictInput{Reason: "harassment"}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.q.GetUserByID(e.ctx, u)
	if !after.RestrictedAt.Equal(*before.RestrictedAt) {
		t.Fatalf("restricted_at changed: %v -> %v", before.RestrictedAt, after.RestrictedAt)
	}
	if after.RestrictionReason == nil || *after.RestrictionReason != "harassment" {
		t.Fatalf("reason %v", after.RestrictionReason)
	}
	got, err := e.q.LatestAppealSince(e.ctx, models.LatestAppealSinceParams{UserID: u, Since: *after.RestrictedAt})
	if err != nil || got.ID != pending.ID || got.Status != "pending" {
		t.Fatalf("latest appeal %+v err=%v", got, err)
	}
	a, _ := e.q.GetAppeal(e.ctx, ap.ID)
	if a.Status != "rejected" {
		t.Fatalf("rejected appeal %+v", a)
	}
	h, _ := svc.History(e.ctx, u)
	if len(h) != 2 || h[0].Action != "suspended" {
		t.Fatalf("history %+v", h)
	}
}

func TestRestrictedContentHidden(t *testing.T) {
	for _, mode := range []string{"suspend", "ban"} {
		t.Run(mode, func(t *testing.T) {
			e := newPubEnv(t)
			defer e.cleanup()
			pub, soc, com, mod := NewPublicService(), NewSocialService(), NewCommentService(), NewModerationService()
			m := e.makeMod("Mody")
			a, b, c := e.user("Aa"), e.user("Bb"), e.user("Cc")
			ta := e.trip(a, "A trip", nil, nil)
			e.publish(ta, false)
			tb := e.trip(b, "B trip", nil, nil)
			e.publish(tb, false)
			if _, err := com.Create(e.ctx, tb, a, types.CommentInput{Body: "from A"}); err != nil {
				t.Fatal(err)
			}
			if _, err := com.Create(e.ctx, tb, b, types.CommentInput{Body: "from B"}); err != nil {
				t.Fatal(err)
			}
			if err := pub.Save(e.ctx, ta, c); err != nil {
				t.Fatal(err)
			}

			inExplore := func() bool {
				r, err := pub.ListTrips(e.ctx, types.ExploreParams{Limit: 1000}, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, it := range r.Trips {
					if it.Trip.ID == ta {
						return true
					}
				}
				return false
			}
			check := func(visible bool) {
				t.Helper()
				if inExplore() != visible {
					t.Fatalf("explore visible=%v want %v", inExplore(), visible)
				}
				if _, err := pub.GetTrip(e.ctx, ta, nil); (err == nil) != visible {
					t.Fatalf("GetTrip err=%v want visible=%v", err, visible)
				}
				sv, err := pub.ListSaved(e.ctx, c)
				if err != nil {
					t.Fatal(err)
				}
				if (len(sv.Trips) == 1) != visible {
					t.Fatalf("saved %d want visible=%v", len(sv.Trips), visible)
				}
				p, err := soc.Profile(e.ctx, a, &c)
				if visible {
					if err != nil || p.Stats.Trips != 1 || len(p.Trips) != 1 {
						t.Fatalf("profile %+v err=%v", p, err)
					}
				} else {
					_, missing := soc.Profile(e.ctx, uuid.New(), &c)
					if httpCode(err) != 404 || missing == nil || err.Error() != missing.Error() {
						t.Fatalf("profile want 404 same as missing user (%v), got %v", missing, err)
					}
				}
				n, err := e.q.CountPublicTripsByOwner(e.ctx, a)
				if err != nil {
					t.Fatal(err)
				}
				if (n == 1) != visible {
					t.Fatalf("count %d want visible=%v", n, visible)
				}
				cs, err := com.List(e.ctx, tb, "", nil)
				if err != nil {
					t.Fatal(err)
				}
				want := 1
				if visible {
					want = 2
				}
				if len(cs.Comments) != want {
					t.Fatalf("comments %d want %d", len(cs.Comments), want)
				}
				for _, ci := range cs.Comments {
					if !visible && ci.Author.ID == a {
						t.Fatal("restricted comment shown")
					}
				}
			}
			check(true)
			in := types.RestrictInput{Reason: "spam"}
			if mode == "suspend" {
				if err := mod.Suspend(e.ctx, m, a, in); err != nil {
					t.Fatal(err)
				}
			} else if err := mod.Ban(e.ctx, m, a, in); err != nil {
				t.Fatal(err)
			}
			check(false)
			if mode == "suspend" {
				if err := mod.Lift(e.ctx, m, a); err != nil {
					t.Fatal(err)
				}
			} else if err := mod.Unban(e.ctx, m, a); err != nil {
				t.Fatal(err)
			}
			check(true)
		})
	}
}

func TestUnsaveRestrictedOwnerTrip(t *testing.T) {
	e := newPubEnv(t)
	defer e.cleanup()
	pub, mod := NewPublicService(), NewModerationService()
	m := e.makeMod("Mody")
	a, c := e.user("Aa"), e.user("Cc")
	ta := e.trip(a, "A trip", nil, nil)
	e.publish(ta, false)
	if err := pub.Save(e.ctx, ta, c); err != nil {
		t.Fatal(err)
	}
	if err := pub.Like(e.ctx, ta, c); err != nil {
		t.Fatal(err)
	}
	if err := mod.Suspend(e.ctx, m, a, types.RestrictInput{Reason: "spam"}); err != nil {
		t.Fatal(err)
	}
	if err := pub.Unsave(e.ctx, ta, c); err != nil {
		t.Fatalf("unsave: %v", err)
	}
	if err := pub.Unlike(e.ctx, ta, c); err != nil {
		t.Fatalf("unlike: %v", err)
	}
	if err := mod.Lift(e.ctx, m, a); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.q.IsSaved(e.ctx, models.IsSavedParams{UserID: c, TripID: ta}); s {
		t.Fatal("save remains")
	}
	if l, _ := e.q.IsLiked(e.ctx, models.IsLikedParams{UserID: c, TripID: ta}); l {
		t.Fatal("like remains")
	}
}

// ---- Latest public ----

func (e *pubEnv) comment(trip, author uuid.UUID, body string) uuid.UUID {
	e.t.Helper()
	cm, err := e.q.InsertComment(e.ctx, models.InsertCommentParams{TripID: trip, AuthorID: author, Body: body})
	if err != nil {
		e.t.Fatalf("insert comment: %v", err)
	}
	return cm.ID
}

func (e *pubEnv) setTripTime(id uuid.UUID, ts time.Time) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, "UPDATE trips SET updated_at=$2 WHERE id=$1", id, ts); err != nil {
		e.t.Fatal(err)
	}
}

func tripIndex(l *types.ModLatest, id uuid.UUID) int {
	for i, it := range l.Trips {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func commentIndex(l *types.ModLatest, id uuid.UUID) int {
	for i, it := range l.Comments {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func TestLatestPublic(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	owner := e.user("Olive")
	commenter := e.user("Cara")
	pub1 := e.trip(owner, "Pub one", nil, nil)
	e.publish(pub1, false)
	pub2 := e.trip(owner, "Pub two", nil, nil)
	e.publish(pub2, false)
	priv := e.trip(owner, "Private", nil, nil)
	c1 := e.comment(pub1, commenter, "on public")
	cPriv := e.comment(priv, commenter, "on private")
	now := time.Now()
	e.setTripTime(pub1, now.Add(-2*time.Minute))
	e.setTripTime(pub2, now.Add(-1*time.Minute))

	l, err := svc.Latest(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	i1, i2 := tripIndex(l, pub1), tripIndex(l, pub2)
	if i1 < 0 || i2 < 0 || i2 > i1 {
		t.Fatalf("trip order pub1=%d pub2=%d", i1, i2)
	}
	if tripIndex(l, priv) >= 0 {
		t.Fatal("private trip listed")
	}
	if got := l.Trips[i1]; got.Title != "Pub one" || got.Owner.ID != owner || got.Owner.Name != "Olive" || got.Owner.Status != "active" {
		t.Fatalf("trip item %+v", got)
	}
	ci := commentIndex(l, c1)
	if ci < 0 {
		t.Fatal("public comment missing")
	}
	if commentIndex(l, cPriv) >= 0 {
		t.Fatal("comment on private trip listed")
	}
	if got := l.Comments[ci]; got.Body != "on public" || got.TripID != pub1 || got.TripTitle != "Pub one" || got.Author.Name != "Cara" {
		t.Fatalf("comment item %+v", got)
	}
}

func TestLatestPublicShowsEdits(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	owner := e.user("Olive")
	trip := e.trip(owner, "T", nil, nil)
	e.publish(trip, false)
	a := e.comment(trip, owner, "A")
	b := e.comment(trip, owner, "B")
	old := time.Now().Add(-time.Hour)
	if _, err := e.pool.Exec(e.ctx, "UPDATE comments SET created_at=$2 WHERE id=$1", a, old); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, "UPDATE comments SET created_at=$2 WHERE id=$1", b, old.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	l, err := svc.Latest(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if commentIndex(l, b) > commentIndex(l, a) {
		t.Fatal("expected B before A before edit")
	}
	if _, err := e.pool.Exec(e.ctx, "UPDATE comments SET edited_at=now() WHERE id=$1", a); err != nil {
		t.Fatal(err)
	}
	l, err = svc.Latest(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	ia, ib := commentIndex(l, a), commentIndex(l, b)
	if ia < 0 || ib < 0 || ia > ib {
		t.Fatalf("edited A should come first: a=%d b=%d", ia, ib)
	}
}

func TestLatestPublicPaging(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	owner := e.user("Olive")
	base := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	ids := map[uuid.UUID]bool{}
	for i := 0; i < 31; i++ {
		id := e.trip(owner, "Page", nil, nil)
		e.publish(id, false)
		e.setTripTime(id, base.Add(time.Duration(i)*time.Minute))
		ids[id] = true
	}
	cursor := base.Add(time.Hour) // above all of ours
	first, err := svc.Latest(e.ctx, &cursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Trips) != 30 {
		t.Fatalf("first page = %d", len(first.Trips))
	}
	for _, it := range first.Trips {
		if !ids[it.ID] {
			t.Skip("shared DB has other rows in the window")
		}
	}
	next := first.Trips[29].ChangedAt
	second, err := svc.Latest(e.ctx, &next)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range second.Trips {
		if ids[it.ID] {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("second page has %d of ours, want 1", n)
	}
}

func TestLatestPublicIncludesRestricted(t *testing.T) {
	e := newPubEnv(t)
	svc := NewModerationService()
	owner := e.user("Olive")
	mod := e.user("Mod")
	if _, err := e.pool.Exec(e.ctx, "UPDATE users SET is_moderator = true WHERE id=$1", mod); err != nil {
		t.Fatal(err)
	}
	trip := e.trip(owner, "Hidden from public", nil, nil)
	e.publish(trip, false)
	cm := e.comment(trip, owner, "hello")
	if err := svc.Suspend(e.ctx, mod, owner, types.RestrictInput{Reason: "spam"}); err != nil {
		t.Fatal(err)
	}
	l, err := svc.Latest(e.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	i := tripIndex(l, trip)
	if i < 0 || l.Trips[i].Owner.Status != "suspended" {
		t.Fatalf("restricted owner's trip: idx=%d", i)
	}
	j := commentIndex(l, cm)
	if j < 0 || l.Comments[j].Author.Status != "suspended" {
		t.Fatalf("restricted author's comment: idx=%d", j)
	}
}
