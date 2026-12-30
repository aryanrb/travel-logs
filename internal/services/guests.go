package services

import (
	"context"
	"errors"
	"io"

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
func (s *GuestService) Page(ctx context.Context, code string) (*types.GuestPageResponse, error) {
	g, err := s.byCode(ctx, code)
	if err != nil {
		return nil, err
	}
	trip, err := s.q.GetTrip(ctx, g.TripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	rawDests, err := s.q.ListDestinations(ctx, trip.ID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	cover, coverPath := trip.CoverImage, (*string)(nil)
	if _, uploaded := cardCoverSource(trip.CoverImage); uploaded {
		p := "/v1/public/guests/" + code + "/cover"
		cover, coverPath = nil, &p
	}
	res := &types.GuestPageResponse{
		Guest: types.GuestPageGuest{Name: g.Name},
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
		return nil, apperror.FromDB(err)
	}
	owner, err := s.q.GetUserByID(ctx, trip.OwnerID)
	if err != nil {
		return nil, apperror.FromDB(err)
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
		return nil, apperror.FromDB(err)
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
		return nil, err
	}
	me := types.Party{Type: "external", ID: g.ID}
	for _, b := range balances {
		if b.Party.Type == me.Type && b.Party.ID == me.ID {
			res.Net = b.Net
		}
	}
	setts, err := s.q.ListSettlements(ctx, trip.ID)
	if err != nil {
		return nil, apperror.FromDB(err)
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
		pending = append(pending, transfer{From: r.party(st.FromUserID, st.FromExternalID), To: r.party(st.ToUserID, st.ToExternalID), Amount: st.Amount})
	}
	var pool *poolInfo
	if p, err := s.q.GetPool(ctx, trip.ID); err == nil {
		pool = &poolInfo{CollectorID: p.CollectorID, PerPerson: p.PerPerson}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.FromDB(err)
	}
	isMe := func(p types.Party) bool { return p.Type == me.Type && p.ID == me.ID }
	for _, t := range settleTransfers(balances, pending, pool) {
		switch {
		case isMe(t.From):
			line := types.GuestPay{ToName: nameOf(t.To), Amount: t.Amount}
			if t.To.Type == "user" {
				if u, err := s.q.GetUserByID(ctx, t.To.ID); err == nil {
					line.PaymentQR, line.PaymentNote = u.PaymentQr, u.PaymentNote
				}
			}
			res.Pay = append(res.Pay, line)
		case isMe(t.To):
			res.Receive = append(res.Receive, types.GuestReceive{FromName: nameOf(t.From), Amount: t.Amount})
		}
	}

	// The costs the guest is part of.
	expenses, err := s.q.ListExpenses(ctx, trip.ID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	shares, err := s.q.ListSharesForTrip(ctx, trip.ID)
	if err != nil {
		return nil, apperror.FromDB(err)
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
		return nil, apperror.FromDB(err)
	}
	for _, e := range entries {
		res.Plan = append(res.Plan, types.GuestPlanEntry{Date: types.Date(e.EntryDate), Time: e.EntryTime, Title: e.Title, Location: e.Location, Planned: e.Planned})
	}
	return res, nil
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
