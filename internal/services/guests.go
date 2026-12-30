package services

import (
	"context"
	"errors"
	"io"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

// GuestService handles guests: people on a trip without an account. Each can get a private link
// (/g/<code>) showing what they owe and the plan, and can join the trip from it.
type GuestService struct {
	db  *pgxpool.Pool
	q   *models.Queries
	log *zap.Logger
}

func NewGuestService() *GuestService {
	return &GuestService{db: db.Client, q: models.New(db.Client), log: zap.L().Named("guests")}
}

func (s *GuestService) guestInTrip(ctx context.Context, tripID, guestID uuid.UUID) (models.ExternalPayer, error) {
	g, err := s.q.GetGuestInTrip(ctx, models.GetGuestInTripParams{ID: guestID, TripID: tripID})
	if errors.Is(err, pgx.ErrNoRows) {
		return g, apperror.NotFound("that person isn't on this trip")
	}
	if err != nil {
		return g, apperror.FromDB(err)
	}
	return g, nil
}

// Link returns the guest's link code, making it the first time (anyone who can add costs).
func (s *GuestService) Link(ctx context.Context, tripID, guestID, userID uuid.UUID) (*types.GuestLinkResponse, error) {
	if _, _, err := requireContributor(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	g, err := s.guestInTrip(ctx, tripID, guestID)
	if err != nil {
		return nil, err
	}
	if g.GuestCode != nil {
		return &types.GuestLinkResponse{Code: *g.GuestCode}, nil
	}
	return s.newCode(ctx, g.ID)
}

// ResetLink replaces the guest's link code; the old link stops working (owner only).
func (s *GuestService) ResetLink(ctx context.Context, tripID, guestID, userID uuid.UUID) (*types.GuestLinkResponse, error) {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	g, err := s.guestInTrip(ctx, tripID, guestID)
	if err != nil {
		return nil, err
	}
	return s.newCode(ctx, g.ID)
}

func (s *GuestService) newCode(ctx context.Context, guestID uuid.UUID) (*types.GuestLinkResponse, error) {
	code, err := newCardCode()
	if err != nil {
		return nil, err
	}
	g, err := s.q.SetGuestCode(ctx, models.SetGuestCodeParams{GuestCode: &code, ID: guestID})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return &types.GuestLinkResponse{Code: *g.GuestCode}, nil
}

func (s *GuestService) byCode(ctx context.Context, code string) (models.ExternalPayer, error) {
	g, err := s.q.GetGuestByCode(ctx, &code)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, apperror.NotFound("this link isn't working")
	}
	if err != nil {
		return g, apperror.FromDB(err)
	}
	return g, nil
}

// Page is what the guest sees from their link: their balance and who to pay, the costs they're part of,
// the plan and who's going. Names are first names only; nothing else about other people.
func (s *GuestService) Page(ctx context.Context, code string, viewer *uuid.UUID) (*types.GuestPageResponse, error) {
	res, _, err := s.page(ctx, code)
	if err != nil || viewer == nil {
		return res, err
	}
	g, err := s.byCode(ctx, code)
	if err != nil {
		return nil, err
	}
	trip, err := s.q.GetTrip(ctx, g.TripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	if *viewer == trip.OwnerID {
		res.Viewer = "on_trip"
		return res, nil
	}
	p, err := s.q.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: trip.ID, UserID: viewer})
	switch {
	case err == nil && p.Status == "accepted":
		res.Viewer = "on_trip"
	case err == nil && p.Status == "revoked":
		res.Viewer = "removed"
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return nil, apperror.FromDB(err)
	}
	return res, nil
}

// page builds the guest page, plus the original address of each pay line's uploaded QR (nil when none),
// which the page itself never shows.
func (s *GuestService) page(ctx context.Context, code string) (*types.GuestPageResponse, []*string, error) {
	g, err := s.byCode(ctx, code)
	if err != nil {
		return nil, nil, err
	}
	trip, err := s.q.GetTrip(ctx, g.TripID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	rawDests, err := s.q.ListDestinations(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	cover, coverPath := trip.CoverImage, (*string)(nil)
	if _, uploaded := cardCoverSource(trip.CoverImage); uploaded {
		p := "/v1/public/guests/" + code + "/cover"
		cover, coverPath = nil, &p
	}
	res := &types.GuestPageResponse{
		Guest: types.GuestPageGuest{Name: publicMemberName(g.Name, false)},
		Trip: types.TripCardTrip{
			Title: trip.Title, CoverImage: cover, CoverPath: coverPath, TripType: trip.TripType, StartLocation: trip.StartLocation,
			StartDate: types.DateFromPtr(trip.StartDate), EndDate: types.DateFromPtr(trip.EndDate), Currency: trip.Currency,
		},
		Destinations: make([]types.TripCardDestination, len(rawDests)),
		Pay:          []types.GuestPay{},
		Receive:      []types.GuestReceive{},
		Expenses:     []types.GuestExpense{},
		Plan:         []types.GuestPlanEntry{},
		Going:        []types.GuestPerson{},
	}
	for i, d := range rawDests {
		res.Destinations[i] = types.TripCardDestination{Name: d.Name, SortOrder: d.SortOrder}
	}

	// Names as a guest may see them: first names, "A traveller" for members who hid theirs.
	parts, err := s.q.ListParticipants(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	owner, err := s.q.GetUserByID(ctx, trip.OwnerID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	userName := map[uuid.UUID]string{trip.OwnerID: publicMemberName(owner.Name, false)}
	if trip.OwnerGoing {
		res.Going = append(res.Going, types.GuestPerson{Name: userName[trip.OwnerID]})
	}
	for _, p := range parts {
		if p.UserID == nil || *p.UserID == trip.OwnerID {
			continue
		}
		name := ""
		if p.UserName != nil {
			name = *p.UserName
		}
		userName[*p.UserID] = publicMemberName(name, p.HideOnPublic)
		if p.Status == "accepted" {
			res.Going = append(res.Going, types.GuestPerson{Name: userName[*p.UserID]})
		}
	}
	guests, err := s.q.ListExternalPayers(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	for _, x := range guests {
		res.Going = append(res.Going, types.GuestPerson{Name: publicMemberName(x.Name, false)})
	}
	nameOf := func(p types.Party) string {
		if p.Type == "user" {
			if n, ok := userName[p.ID]; ok {
				return n
			}
			return "A traveller"
		}
		return publicMemberName(p.Name, false)
	}

	// Money, settled the same way as the Balances screen.
	balances, err := computeTripBalances(ctx, s.q, trip.ID)
	if err != nil {
		return nil, nil, err
	}
	me := types.Party{Type: "external", ID: g.ID}
	for _, b := range balances {
		if b.Party.Type == me.Type && b.Party.ID == me.ID {
			res.Net = b.Net
		}
	}
	// Repayments waiting to be confirmed count already, as they do on the Balances screen.
	setts, err := s.q.ListSettlements(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	r := newPartyResolver(ctx, s.q)
	var pending []transfer
	for _, st := range setts {
		if st.Status != "pending" || st.Kind == "contribution" {
			continue
		}
		if _, ok := mkKey(st.FromUserID, st.FromExternalID); !ok {
			continue
		}
		if _, ok := mkKey(st.ToUserID, st.ToExternalID); !ok {
			continue
		}
		t := transfer{From: r.party(st.FromUserID, st.FromExternalID), To: r.party(st.ToUserID, st.ToExternalID), Amount: st.Amount}
		pending = append(pending, t)
		if t.From.Type == me.Type && t.From.ID == me.ID {
			res.Net += t.Amount
			res.Waiting += t.Amount
		}
		if t.To.Type == me.Type && t.To.ID == me.ID {
			res.Net -= t.Amount
		}
	}
	var pool *poolInfo
	if p, err := s.q.GetPool(ctx, trip.ID); err == nil {
		pool = &poolInfo{CollectorID: p.CollectorID, PerPerson: p.PerPerson}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, apperror.FromDB(err)
	}
	var qrs []*string
	isMe := func(p types.Party) bool { return p.Type == me.Type && p.ID == me.ID }
	for _, t := range settleTransfers(balances, pending, pool) {
		switch {
		case isMe(t.From):
			line := types.GuestPay{ToName: nameOf(t.To), Amount: t.Amount}
			var qr *string
			if t.To.Type == "user" {
				if u, err := s.q.GetUserByID(ctx, t.To.ID); err == nil {
					line.PaymentNote = u.PaymentNote
					if src, uploaded := cardCoverSource(u.PaymentQr); uploaded {
						path := "/v1/public/guests/" + code + "/qr/" + strconv.Itoa(len(res.Pay))
						line.PaymentQRPath, qr = &path, &src
					} else {
						line.PaymentQR = u.PaymentQr
					}
				}
			}
			res.Pay = append(res.Pay, line)
			qrs = append(qrs, qr)
		case isMe(t.To):
			res.Receive = append(res.Receive, types.GuestReceive{FromName: nameOf(t.From), Amount: t.Amount})
		}
	}

	// The costs the guest is part of.
	expenses, err := s.q.ListExpenses(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	shares, err := s.q.ListSharesForTrip(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	mine := map[uuid.UUID]int64{}
	for _, sh := range shares {
		if sh.ExternalID != nil && *sh.ExternalID == g.ID {
			mine[sh.ExpenseID] += sh.Amount
		}
	}
	for _, e := range expenses {
		if share, ok := mine[e.ID]; ok {
			res.Expenses = append(res.Expenses, types.GuestExpense{Title: e.Title, Date: types.Date(e.ExpenseDate), Amount: e.Amount, MyShare: share})
		}
	}

	entries, err := s.q.ListEntries(ctx, trip.ID)
	if err != nil {
		return nil, nil, apperror.FromDB(err)
	}
	for _, e := range entries {
		res.Plan = append(res.Plan, types.GuestPlanEntry{Date: types.Date(e.EntryDate), Time: e.EntryTime, Title: e.Title, Location: e.Location, Planned: e.Planned})
	}
	return res, qrs, nil
}

// qrSource is the original address of pay line n's uploaded QR.
func (s *GuestService) qrSource(ctx context.Context, code string, n int) (string, error) {
	_, qrs, err := s.page(ctx, code)
	if err != nil {
		return "", err
	}
	if n < 0 || n >= len(qrs) || qrs[n] == nil {
		return "", apperror.NotFound("there's no QR code here")
	}
	return *qrs[n], nil
}

// QR streams pay line n's uploaded payment QR, so its address (which names its uploader) stays private.
func (s *GuestService) QR(ctx context.Context, code string, n int) (io.ReadCloser, string, error) {
	src, err := s.qrSource(ctx, code, n)
	if err != nil {
		return nil, "", err
	}
	return fetchImage(ctx, src)
}

// Cover streams the trip's uploaded cover for the guest page.
func (s *GuestService) Cover(ctx context.Context, code string) (io.ReadCloser, string, error) {
	g, err := s.byCode(ctx, code)
	if err != nil {
		return nil, "", err
	}
	trip, err := s.q.GetTrip(ctx, g.TripID)
	if err != nil {
		return nil, "", apperror.FromDB(err)
	}
	return fetchCover(ctx, trip.CoverImage)
}

// moveGuestToUser hands a guest's expenses paid, shares and repayments to an account, adding shares
// together where both are on one cost and dropping repayments between them, then deletes the guest.
// Balances stay the same. Runs inside the caller's transaction.
func moveGuestToUser(ctx context.Context, qtx *models.Queries, tripID, guestID, userID uuid.UUID) error {
	g, u := &guestID, &userID
	steps := []func() error{
		func() error {
			return qtx.MoveGuestPayer(ctx, models.MoveGuestPayerParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			return qtx.MarkGuestSharedByBothCustom(ctx, models.MarkGuestSharedByBothCustomParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			return qtx.AddGuestSharesSharedByBoth(ctx, models.AddGuestSharesSharedByBothParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			return qtx.DeleteGuestSharesSharedByBoth(ctx, models.DeleteGuestSharesSharedByBothParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			return qtx.MoveGuestShares(ctx, models.MoveGuestSharesParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			return qtx.MoveGuestSettlementsFrom(ctx, models.MoveGuestSettlementsFromParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			return qtx.MoveGuestSettlementsTo(ctx, models.MoveGuestSettlementsToParams{TripID: tripID, GuestID: g, UserID: u})
		},
		func() error {
			_, err := qtx.DeleteSelfSettlements(ctx, models.DeleteSelfSettlementsParams{TripID: tripID, UserID: u})
			return err
		},
		func() error { return qtx.DeleteGuest(ctx, guestID) },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return apperror.FromDB(err)
		}
	}
	return nil
}

// Join: the signed-in person takes over the guest's spot from the guest's link. They become a member
// (viewer, or the role of an invite they were waiting on), the guest's money records move to them, and
// the owner is told and can undo it. Someone already on the trip can't (409): the owner merges instead.
// Someone removed from the trip can't come back this way (403).
func (s *GuestService) Join(ctx context.Context, code string, userID uuid.UUID) (uuid.UUID, error) {
	g, err := s.byCode(ctx, code)
	if err != nil {
		return uuid.Nil, err
	}
	trip, err := s.q.GetTrip(ctx, g.TripID)
	if err != nil {
		return uuid.Nil, apperror.FromDB(err)
	}
	onTrip := apperror.Conflict("you're already on this trip, so this link is for " + publicMemberName(g.Name, false) + ". Send it to them")
	if userID == trip.OwnerID {
		return uuid.Nil, onTrip
	}
	p, err := s.q.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: trip.ID, UserID: &userID})
	hasRow := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, apperror.FromDB(err)
	}
	// Invited by email and not accepted yet: accept that invitation (with its role) rather than adding a
	// second row for the same person.
	emailInvite := false
	if !hasRow {
		if u, err := s.q.GetUserByID(ctx, userID); err == nil {
			if inv, err := s.q.GetPendingEmailInvite(ctx, models.GetPendingEmailInviteParams{TripID: trip.ID, Email: u.Email}); err == nil {
				p, hasRow, emailInvite = inv, true, true
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return uuid.Nil, apperror.FromDB(err)
			}
		}
	}
	if hasRow && p.Status == "accepted" {
		return uuid.Nil, onTrip
	}
	if hasRow && p.Status == "revoked" {
		return uuid.Nil, apperror.Forbidden("you were removed from this trip. Ask the organiser to add you again")
	}

	err = inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		// Lock the guest first: whoever gets here second finds the guest gone and the link dead.
		if _, err := qtx.LockGuestByCode(ctx, models.LockGuestByCodeParams{ID: g.ID, GuestCode: &code}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, apperror.NotFound("this link isn't working")
			}
			return nil, apperror.FromDB(err)
		}
		if emailInvite {
			if err := qtx.ClaimParticipant(ctx, models.ClaimParticipantParams{UserID: &userID, ID: p.ID}); err != nil {
				return nil, apperror.FromDB(err)
			}
		} else if hasRow {
			if err := qtx.AcceptParticipant(ctx, p.ID); err != nil {
				return nil, apperror.FromDB(err)
			}
		} else {
			tok := uuid.NewString()
			np, err := qtx.InsertParticipant(ctx, models.InsertParticipantParams{TripID: trip.ID, UserID: &userID, Role: "viewer", Status: "accepted", InviteToken: &tok})
			if err != nil {
				return nil, apperror.FromDB(err)
			}
			if err := qtx.AcceptParticipant(ctx, np.ID); err != nil {
				return nil, apperror.FromDB(err)
			}
		}
		if err := moveGuestToUser(ctx, qtx, trip.ID, g.ID, userID); err != nil {
			return nil, err
		}
		if _, err := qtx.InsertGuestJoin(ctx, models.InsertGuestJoinParams{TripID: trip.ID, UserID: userID, Name: g.Name, Contact: g.Contact}); err != nil {
			return nil, apperror.FromDB(err)
		}
		return &activity{TripID: trip.ID, Action: "updated", SubjectType: "participant", SubjectID: &userID,
			Data: eventData{Title: g.Name + " joined"}}, nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	name := g.Name
	notify(ctx, s.q, notifyParams{UserID: trip.OwnerID, Type: "guest_joined", ActorID: &userID, TripID: &trip.ID, Detail: &name})
	return trip.ID, nil
}

// Merge hands a guest's records to the owner or an accepted member, for a guest who already has an
// account on the trip. Owner only; balances stay the same.
func (s *GuestService) Merge(ctx context.Context, tripID, guestID, toUserID, userID uuid.UUID) error {
	trip, err := requireOwner(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	g, err := s.guestInTrip(ctx, tripID, guestID)
	if err != nil {
		return err
	}
	if toUserID != trip.OwnerID {
		p, err := s.q.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: tripID, UserID: &toUserID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.Status != "accepted") {
			return apperror.BadRequest("choose someone on this trip")
		}
		if err != nil {
			return apperror.FromDB(err)
		}
	}
	return inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		// Lock the guest: a guest joining from their link at the same moment can't take it too.
		if _, err := qtx.LockGuestInTrip(ctx, models.LockGuestInTripParams{ID: g.ID, TripID: tripID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, apperror.NotFound("that person isn't on this trip any more")
			}
			return nil, apperror.FromDB(err)
		}
		if err := moveGuestToUser(ctx, qtx, tripID, g.ID, toUserID); err != nil {
			return nil, err
		}
		toName := "someone on the trip"
		if u, err := qtx.GetUserByID(ctx, toUserID); err == nil {
			toName = u.Name
		}
		return &activity{TripID: tripID, Action: "updated", SubjectType: "participant", SubjectID: &toUserID,
			Data: eventData{Title: g.Name + " → " + toName}}, nil
	})
}

// ListJoins lists guests who joined from their link and haven't been undone (owner only).
func (s *GuestService) ListJoins(ctx context.Context, tripID, userID uuid.UUID) ([]types.GuestJoinResponse, error) {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	rows, err := s.q.ListGuestJoins(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := make([]types.GuestJoinResponse, len(rows))
	for i, r := range rows {
		out[i] = types.GuestJoinResponse{ID: r.ID, Name: r.Name, UserID: r.UserID, UserName: r.UserName, CreatedAt: r.CreatedAt}
	}
	return out, nil
}

// Undo reverses a guest join: everything the account holds on the trip (including what it added since
// joining) goes back to a guest with the original name and contact, and the account is removed. Owner
// only. Refused while the account collects the trip's pool, since a guest can't.
func (s *GuestService) Undo(ctx context.Context, tripID, joinID, userID uuid.UUID) error {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return err
	}
	j, err := s.q.GetOpenGuestJoin(ctx, models.GetOpenGuestJoinParams{ID: joinID, TripID: tripID})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperror.NotFound("that join was already undone")
	}
	if err != nil {
		return apperror.FromDB(err)
	}
	if pool, err := s.q.GetPool(ctx, tripID); err == nil && pool.CollectorID == j.UserID {
		return apperror.Conflict("they collect the trip's pool. Make someone else the collector first")
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return apperror.FromDB(err)
	}
	guests, err := s.q.ListExternalPayers(ctx, tripID)
	if err != nil {
		return apperror.FromDB(err)
	}
	name := freeGuestName(j.Name, guests)

	return inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		g, err := qtx.InsertGuest(ctx, models.InsertGuestParams{TripID: tripID, Name: name, Contact: j.Contact})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		gid, uid := &g.ID, &j.UserID
		steps := []func() error{
			func() error {
				return qtx.MovePayerToGuest(ctx, models.MovePayerToGuestParams{TripID: tripID, GuestID: gid, UserID: uid})
			},
			func() error {
				return qtx.MoveSharesToGuest(ctx, models.MoveSharesToGuestParams{TripID: tripID, GuestID: gid, UserID: uid})
			},
			func() error {
				return qtx.MoveSettlementsFromToGuest(ctx, models.MoveSettlementsFromToGuestParams{TripID: tripID, GuestID: gid, UserID: uid})
			},
			func() error {
				return qtx.MoveSettlementsToToGuest(ctx, models.MoveSettlementsToToGuestParams{TripID: tripID, GuestID: gid, UserID: uid})
			},
			func() error { return qtx.MarkGuestJoinUndone(ctx, j.ID) },
		}
		for _, step := range steps {
			if err := step(); err != nil {
				return nil, apperror.FromDB(err)
			}
		}
		p, err := qtx.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: tripID, UserID: uid})
		if err == nil {
			if err := qtx.SetParticipantStatus(ctx, models.SetParticipantStatusParams{Status: "revoked", ID: p.ID, TripID: tripID}); err != nil {
				return nil, apperror.FromDB(err)
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.FromDB(err)
		}
		return &activity{TripID: tripID, Action: "updated", SubjectType: "participant", SubjectID: uid,
			Data: eventData{Title: "Undid " + j.Name + " joining"}}, nil
	})
}

// freeGuestName is name, or "name (2)", "name (3)"… when another guest on the trip already has it.
func freeGuestName(name string, guests []models.ExternalPayer) string {
	taken := make(map[string]bool, len(guests))
	for _, g := range guests {
		taken[g.Name] = true
	}
	if !taken[name] {
		return name
	}
	for n := 2; ; n++ {
		if c := name + " (" + strconv.Itoa(n) + ")"; !taken[c] {
			return c
		}
	}
}
