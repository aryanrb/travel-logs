package v1

import (
	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	handlers "travel-service/internal/handler"
	service "travel-service/internal/services"
)

// Prefix is the path the v1 group is mounted at. c.Path() includes it, so the
// suspended-user allowlist keys must too.
const Prefix = "/v1"

// suspendedWrites are the only non-GET/HEAD routes a suspended user may call,
// keyed "METHOD " + the full route template. Keep in step with the routes below.
var suspendedWrites = map[string]bool{
	"POST " + Prefix + "/trips/:id/settlements":              true,
	"POST " + Prefix + "/trips/:id/settlements/:sid/confirm": true,
	"POST " + Prefix + "/trips/:id/settlements/:sid/dispute": true,
	"POST " + Prefix + "/trips/:id/settlements/:sid/reask":   true,
	"DELETE " + Prefix + "/trips/:id/settlements/:sid":       true,
	"POST " + Prefix + "/me/notifications/read":              true,
	"POST " + Prefix + "/me/appeal":                          true,
	// Suspended people still get notifications, so they may manage phone alerts.
	"POST " + Prefix + "/me/push-subscriptions":   true,
	"DELETE " + Prefix + "/me/push-subscriptions": true,
	"PUT " + Prefix + "/me/alert-settings":        true,
	"PUT " + Prefix + "/trips/:id/mute":           true,
}

// Load mounts all v1 routes. Auth (register/login) is public; everything else
// sits behind the JWT middleware. Trip-scoped permission checks happen in the
// service layer, not here (core rule 7).
func Load(router *echo.Group) {
	ah := handlers.NewAuthHandler()
	ph := handlers.NewParticipantHandler()
	th := handlers.NewTripHandler()
	tl := handlers.NewTimelineHandler()
	tr := handlers.NewTransportHandler()
	eh := handlers.NewExpenseHandler()
	sh := handlers.NewSettlementHandler()
	smh := handlers.NewSummaryHandler()
	pub := handlers.NewPublicHandler()
	ev := handlers.NewEventHandler()
	rsvp := handlers.NewRSVPHandler()
	ppl := handlers.NewPeopleHandler()
	poolH := handlers.NewPoolHandler()
	cmt := handlers.NewCommentHandler()
	nh := handlers.NewNotificationHandler()
	chat := handlers.NewChatHandler()
	mod := handlers.NewModerationHandler()
	push := handlers.NewPushHandler()
	rem := handlers.NewRemindersHandler()
	todos := handlers.NewTodoHandler()
	alerts := handlers.NewAlertSettingsHandler()
	pay := handlers.NewPaymentHandler()
	cards := handlers.NewCardHandler()
	guests := handlers.NewGuestHandler()

	// Public — no auth (a bearer token, if sent, is read only where noted optional)
	// Google is the only way in: email/password sign-up and login are switched off.
	router.POST("/auth/google", ah.GoogleLogin) // verify Google ID token; logs in or signs up
	router.GET("/public/trips", pub.List)
	router.GET("/public/trips/:id", pub.Get)
	router.GET("/public/trips/:id/similar", pub.Similar)
	router.GET("/public/cards/:code", cards.Get)
	router.GET("/public/cards/:code/cover", cards.Cover)
	router.GET("/public/guests/:code", guests.Page) // auth optional
	router.GET("/public/guests/:code/qr/:n", guests.QR)
	router.GET("/public/guests/:code/cover", guests.Cover)
	router.GET("/join/:token", rsvp.Join)              // auth optional
	router.GET("/users/:id/profile", ppl.Profile)      // auth optional
	router.GET("/public/trips/:id/comments", cmt.List) // auth optional
	router.POST("/internal/reminders", rem.Run)        // X-Cron-Secret; 404 unless CRON_SECRET is set

	// Authenticated
	users := service.NewUserService()
	p := router.Group("", auth.Middleware, auth.RequireActiveUser(users.Status, suspendedWrites))
	p.PUT("/join/:token/rsvp", rsvp.Reply)
	p.POST("/public/trips/:id/comments", cmt.Create)
	p.PUT("/comments/:id", cmt.Update)
	p.DELETE("/comments/:id", cmt.Delete)

	// People graph
	p.GET("/users/search", ppl.Search) // ?q= name or exact email; registered before /users/:id routes
	p.POST("/users/:id/follow", ppl.Follow)
	p.DELETE("/users/:id/follow", ppl.Unfollow)
	p.POST("/users/:id/friend", ppl.Friend)
	p.DELETE("/users/:id/friend", ppl.Unfriend)
	p.GET("/me/friends", ppl.Friends)
	p.POST("/users/:id/block", ppl.Block)
	p.DELETE("/users/:id/block", ppl.Unblock)
	p.GET("/me/blocked", ppl.Blocked)
	p.POST("/reports", ppl.Report)
	p.GET("/me/notifications", nh.List)
	p.POST("/me/notifications/read", nh.MarkRead)
	p.GET("/push/key", push.Key) // {enabled, public_key}
	p.POST("/me/push-subscriptions", push.Subscribe)
	p.DELETE("/me/push-subscriptions", push.Unsubscribe)
	p.GET("/me/alert-settings", alerts.Get)
	p.PUT("/me/alert-settings", alerts.SetTypes)
	p.GET("/me", ah.Me)
	p.PUT("/me", ah.UpdateProfile)
	p.PUT("/me/payment", pay.Set) // {payment_qr, payment_note}; both replaced, empty clears
	p.POST("/me/appeal", mod.Appeal)
	p.POST("/invites/accept", ph.Accept)
	p.POST("/invites/decline", ph.Decline)
	p.GET("/me/invites", ph.MyInvites)
	p.GET("/me/saved-trips", pub.ListSaved)
	p.POST("/public/trips/:id/copy", pub.Copy) // copy-as-template needs the caller
	p.PUT("/public/trips/:id/save", pub.Save)
	p.DELETE("/public/trips/:id/save", pub.Unsave)
	p.POST("/public/trips/:id/like", pub.Like)
	p.DELETE("/public/trips/:id/like", pub.Unlike)

	// Moderators only (is_moderator is switched on by hand in the database)
	m := p.Group("/mod", auth.RequireModerator(users.Status))
	m.GET("/usage", handlers.NewUsageHandler().Report)
	m.GET("/reports", mod.Reports)
	m.POST("/reports/:id/resolve", mod.Resolve)
	m.GET("/latest", mod.Latest)
	m.POST("/trips/:id/unpublish", mod.UnpublishTrip)
	m.DELETE("/comments/:id", mod.DeleteComment)
	m.POST("/users/:id/suspend", mod.Suspend)
	m.DELETE("/users/:id/suspend", mod.Lift)
	m.POST("/users/:id/ban", mod.Ban)
	m.DELETE("/users/:id/ban", mod.Unban)
	m.GET("/users/:id/history", mod.History)
	m.GET("/appeals", mod.Appeals)
	m.POST("/appeals/:id/reject", mod.RejectAppeal)

	p.POST("/guests/:code/join", guests.Join) // take over a guest's spot from their link
	t := p.Group("/trips")
	t.POST("", th.Create)
	t.GET("", th.List)
	t.GET("/:id", th.Get)
	t.PUT("/:id", th.Update)
	t.DELETE("/:id", th.Delete)
	t.POST("/:id/publish", th.SetPublic)
	t.POST("/:id/archive", th.Archive)
	t.POST("/:id/unarchive", th.Unarchive)
	t.PUT("/:id/budget", th.SetBudget)
	t.GET("/:id/activity", ev.Activity)
	t.GET("/:id/payment-details", pay.ForTrip) // how members like to be paid back
	t.POST("/:id/destinations", th.AddDestination)
	t.DELETE("/:id/destinations/:destID", th.DeleteDestination)

	// Trip chat (everyone on the trip)
	t.GET("/:id/messages", chat.List)
	t.POST("/:id/messages", chat.Post)
	t.POST("/:id/messages/read", chat.MarkRead)
	t.DELETE("/:id/messages/:messageId", chat.Delete)

	// Whether my name shows on the trip's public page
	t.GET("/:id/public-name", pub.PublicName)
	t.PUT("/:id/public-name", pub.SetPublicName)

	// Phone alerts for this trip, per person
	t.GET("/:id/mute", alerts.TripMuted)
	t.PUT("/:id/mute", alerts.MuteTrip)

	// Shared to-do list (everyone reads; contributors add and edit; the assignee can tick off)
	t.GET("/:id/todos", todos.List)
	t.POST("/:id/todos", todos.Create)
	t.PUT("/:id/todos/:todoId", todos.Update)
	t.POST("/:id/todos/:todoId/done", todos.SetDone)
	t.DELETE("/:id/todos/:todoId", todos.Delete)

	// RSVP invite links (organiser = trip owner)
	t.GET("/:id/guests/:guestId/link", guests.Link)
	t.POST("/:id/guests/:guestId/merge", guests.Merge)
	t.GET("/:id/guest-joins", guests.Joins)
	t.POST("/:id/guest-joins/:joinId/undo", guests.Undo)
	t.POST("/:id/guests/:guestId/link/reset", guests.ResetLink)
	t.GET("/:id/card-link", cards.Show)
	t.POST("/:id/card-link", cards.Create)
	t.DELETE("/:id/card-link", cards.TurnOff)
	t.GET("/:id/invite-link", rsvp.GetLink)
	t.PUT("/:id/invite-link", rsvp.UpsertLink)
	t.POST("/:id/invite-link/reset", rsvp.ResetLink)
	t.GET("/:id/rsvps", rsvp.ListRSVPs)
	t.POST("/:id/rsvps/:rsvpId/approve", rsvp.Approve)
	t.DELETE("/:id/rsvps/:rsvpId", rsvp.DeleteRSVP)
	t.PUT("/:id/owner-going", rsvp.SetOwnerGoing)

	// Participants & invitations
	t.POST("/:id/participants", ph.Invite)
	t.GET("/:id/participants", ph.List)
	t.PUT("/:id/participants/:pid/role", ph.ChangeRole)
	t.DELETE("/:id/participants/:pid", ph.Remove)
	t.POST("/:id/participants/:pid/replace", ph.Replace)

	// Timeline
	t.POST("/:id/entries", tl.CreateEntry)
	t.GET("/:id/entries", tl.ListEntries)
	t.PUT("/:id/entries/:eid", tl.UpdateEntry)
	t.DELETE("/:id/entries/:eid", tl.DeleteEntry)

	// Photos
	t.POST("/:id/photos", tl.AddPhoto)
	t.GET("/:id/photos", tl.ListPhotos)
	t.DELETE("/:id/photos/:pid", tl.DeletePhoto)

	// Transportation
	t.POST("/:id/transportation", tr.Create)
	t.GET("/:id/transportation", tr.List)
	t.PUT("/:id/transportation/:tid", tr.Update)
	t.DELETE("/:id/transportation/:tid", tr.Delete)

	// Expenses & external payers
	t.POST("/:id/expenses", eh.Create)
	t.GET("/:id/expenses", eh.List)
	t.GET("/:id/expenses/:eid", eh.Get)
	t.PUT("/:id/expenses/:eid", eh.Update)
	t.DELETE("/:id/expenses/:eid", eh.Delete)
	t.GET("/:id/external-payers", eh.ListExternalPayers)
	t.POST("/:id/external-payers", eh.CreateExternalPayer)

	// Settlements & balances
	t.GET("/:id/balances", sh.Balances)
	t.GET("/:id/settlements", sh.List)
	t.POST("/:id/settlements", sh.Create)
	t.POST("/:id/settlements/:sid/confirm", sh.Confirm)
	t.POST("/:id/settlements/:sid/dispute", sh.Dispute)
	t.POST("/:id/settlements/:sid/reask", sh.Reask)
	t.DELETE("/:id/settlements/:sid", sh.Delete)

	// Trip pool (optional)
	t.GET("/:id/pool", poolH.Get)
	t.PUT("/:id/pool", poolH.Set)
	t.DELETE("/:id/pool", poolH.Delete)
	t.PUT("/:id/pool/qr", poolH.SetPaymentQR)
	t.POST("/:id/pool/remind", poolH.Remind)

	// Summary
	t.GET("/:id/summary", smh.Get)
}
