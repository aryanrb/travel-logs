package services

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

type SettlementService struct {
	q   *models.Queries
	db  *pgxpool.Pool
	log *zap.Logger
}

func NewSettlementService() *SettlementService {
	return &SettlementService{q: models.New(db.Client), db: db.Client, log: zap.L().Named("SettlementService")}
}

// partyKey identifies a party (user or external) for balance aggregation.
type partyKey struct {
	isUser bool
	id     uuid.UUID
}

type balanceAgg struct {
	paid, share, settledPaid, settledRecv int64
}

// settlementStatus applies the confirm-on-receive rule: a settlement counts
// (completed) only when recorded by someone who may answer for the receiver
// (canComplete); otherwise it is stored pending until confirmed, whatever was requested.
func settlementStatus(requested string, canComplete bool) string {
	if requested == "completed" && !canComplete {
		return "pending"
	}
	return requested
}

// ownerAnswersFor reports whether the trip owner answers for a receiver who can't answer
// themselves: an external party, or a user who isn't an accepted member of the trip.
func ownerAnswersFor(ctx context.Context, q *models.Queries, tripID uuid.UUID, toUser *uuid.UUID) bool {
	if toUser == nil {
		return true
	}
	p, err := q.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: tripID, UserID: toUser})
	return err != nil || p.Status != "accepted"
}

// mayAnswer reports whether userID may say a payment to (toUser, kind) arrived or didn't:
// the receiver; for an ordinary repayment also the owner, when the receiver can't answer.
// Pool contributions only by their receiver, the collector.
func mayAnswer(ctx context.Context, q *models.Queries, tripID uuid.UUID, role string, userID uuid.UUID, toUser *uuid.UUID, kind string) bool {
	if toUser != nil && *toUser == userID {
		return true
	}
	return role == RoleOwner && kind != "contribution" && ownerAnswersFor(ctx, q, tripID, toUser)
}

func mkKey(userID, externalID *uuid.UUID) (partyKey, bool) {
	switch {
	case userID != nil:
		return partyKey{true, *userID}, true
	case externalID != nil:
		return partyKey{false, *externalID}, true
	default:
		return partyKey{}, false
	}
}

// aggregateBalances is the pure settlement math (no DB), kept separate so it can
// be unit-tested. Net = paid − share + settledPaid − settledReceived.
// Only COMPLETED settlements move balances — a pending/intended repayment does
// not (core rule 11). A payer is never auto-added to the share side (rule 5): a
// party only accrues `share` if they appear in an expense_shares row.
func aggregateBalances(expenses []models.Expense, shares []models.ListTripSharesRow, settlements []models.Settlement) map[partyKey]*balanceAgg {
	m := map[partyKey]*balanceAgg{}
	get := func(k partyKey) *balanceAgg {
		if m[k] == nil {
			m[k] = &balanceAgg{}
		}
		return m[k]
	}
	for _, e := range expenses {
		if k, ok := mkKey(e.PaidByUserID, e.PaidByExternalID); ok {
			get(k).paid += e.Amount
		}
	}
	for _, sh := range shares {
		if k, ok := mkKey(sh.UserID, sh.ExternalID); ok {
			get(k).share += sh.Amount
		}
	}
	for _, st := range settlements {
		if st.Status != "completed" {
			continue
		}
		if k, ok := mkKey(st.FromUserID, st.FromExternalID); ok {
			get(k).settledPaid += st.Amount
		}
		if k, ok := mkKey(st.ToUserID, st.ToExternalID); ok {
			get(k).settledRecv += st.Amount
		}
	}
	return m
}

// computeTripBalances builds the named, sorted balance list for a trip. Shared
// by the settlements endpoint and the trip summary.
func computeTripBalances(ctx context.Context, q *models.Queries, tripID uuid.UUID) ([]types.BalanceEntry, error) {
	expenses, err := q.ListExpenses(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	shares, err := q.ListTripShares(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	setts, err := q.ListSettlements(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}

	agg := aggregateBalances(expenses, shares, setts)
	r := newPartyResolver(ctx, q)
	entries := make([]types.BalanceEntry, 0, len(agg))
	for k, v := range agg {
		var uid, eid *uuid.UUID
		id := k.id
		if k.isUser {
			uid = &id
		} else {
			eid = &id
		}
		entries = append(entries, types.BalanceEntry{
			Party:           r.party(uid, eid),
			TotalPaid:       v.paid,
			TotalShare:      v.share,
			SettledPaid:     v.settledPaid,
			SettledReceived: v.settledRecv,
			Net:             v.paid - v.share + v.settledPaid - v.settledRecv,
		})
	}
	// Deterministic order: largest creditor first, then by name.
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Net != entries[j].Net {
			return entries[i].Net > entries[j].Net
		}
		return entries[i].Party.Name < entries[j].Party.Name
	})
	return entries, nil
}

func (s *SettlementService) Balances(ctx context.Context, tripID, userID uuid.UUID) (*types.BalancesResponse, error) {
	_, trip, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	entries, err := computeTripBalances(ctx, s.q, tripID)
	if err != nil {
		return nil, err
	}
	return &types.BalancesResponse{Currency: trip.Currency, Balances: entries}, nil
}

// ─── Settlement CRUD ─────────────────────────────────────────────────────────

func (s *SettlementService) List(ctx context.Context, tripID, userID uuid.UUID) ([]models.Settlement, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	rows, err := s.q.ListSettlements(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return rows, nil
}

func (s *SettlementService) Create(ctx context.Context, tripID, userID uuid.UUID, in types.SettlementInput) (*models.Settlement, error) {
	role, trip, err := requireContributor(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	if in.Amount <= 0 {
		return nil, apperror.UnprocessableEntity("amount must be greater than 0 (in minor units)")
	}
	if in.SettledDate.Time().IsZero() {
		return nil, apperror.UnprocessableEntity("settled_date is required (YYYY-MM-DD)")
	}
	status := "completed"
	if in.Status != nil {
		if *in.Status != "completed" && *in.Status != "pending" {
			return nil, apperror.UnprocessableEntity("status must be 'completed' or 'pending'")
		}
		status = *in.Status
	}
	kind := "repayment"
	if in.Kind != nil {
		if *in.Kind != "repayment" && *in.Kind != "contribution" {
			return nil, apperror.UnprocessableEntity("kind must be 'repayment' or 'contribution'")
		}
		kind = *in.Kind
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, apperror.Internal("could not start transaction")
	}
	defer tx.Rollback(ctx)
	qtx := s.q.WithTx(tx)

	fromUser, fromExt, err := resolvePartyRef(ctx, qtx, tripID, in.From)
	if err != nil {
		return nil, err
	}
	toUser, toExt, err := resolvePartyRef(ctx, qtx, tripID, in.To)
	if err != nil {
		return nil, err
	}
	fk, _ := mkKey(fromUser, fromExt)
	tk, _ := mkKey(toUser, toExt)
	if fk == tk {
		return nil, apperror.UnprocessableEntity("a settlement must be between two different parties")
	}

	// A contribution is money into the pool: the recipient must be the collector.
	if kind == "contribution" {
		pool, err := qtx.GetPool(ctx, tripID)
		if err != nil {
			return nil, apperror.UnprocessableEntity("this trip has no pool to contribute to")
		}
		if toUser == nil || *toUser != pool.CollectorID {
			return nil, apperror.UnprocessableEntity("a contribution must be paid to the pool collector")
		}
		// Pool money is the collector's to track: anyone else may only say they've
		// paid in themselves, and not even the owner can record it for someone.
		if userID != pool.CollectorID && (fromUser == nil || *fromUser != userID) {
			return nil, apperror.Forbidden("only the collector can record payments into the pool for other people")
		}
	}

	// Money counts only once the receiver agrees it arrived: only the receiver may
	// record a settlement completed, or the owner for a receiver who can't answer
	// (for the pool, only the collector). Anyone else's, the owner's own included,
	// is stored pending, whatever was sent, until confirmed (core money rule).
	canComplete := mayAnswer(ctx, qtx, tripID, role, userID, toUser, kind)
	status = settlementStatus(status, canComplete)

	st, err := qtx.InsertSettlement(ctx, models.InsertSettlementParams{
		TripID:         tripID,
		FromUserID:     fromUser,
		FromExternalID: fromExt,
		ToUserID:       toUser,
		ToExternalID:   toExt,
		Amount:         in.Amount,
		SettledDate:    in.SettledDate.Time(),
		Status:         status,
		Notes:          in.Notes,
		RecordedBy:     userID,
		Kind:           kind,
	})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	cur := trip.Currency
	if err := recordActivity(ctx, qtx, userID, activity{
		TripID: tripID, Action: "created", SubjectType: "settlement", SubjectID: &st.ID,
		Data: eventData{Title: "settlement", Amount: &st.Amount, Currency: &cur},
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, apperror.Internal("could not save settlement")
	}
	if status == "pending" { // counted straight away (recorded by the receiver) — no ping.
		notifyPending(ctx, s.q, trip, st, userID)
	}
	afterRepayment(ctx, s.q, tripID)
	return &st, nil
}

// notifyPending asks whoever must confirm a pending payment. A contribution → the
// collector (pool_contribution); an ordinary repayment → the receiver, or the trip
// owner when the receiver can't answer (no account, or no longer on the trip).
func notifyPending(ctx context.Context, q *models.Queries, trip models.Trip, st models.Settlement, actor uuid.UUID) {
	typ, recipient := "settlement_pending", trip.OwnerID
	switch {
	case st.Kind == "contribution" && st.ToUserID != nil:
		typ, recipient = "pool_contribution", *st.ToUserID
	case !ownerAnswersFor(ctx, q, trip.ID, st.ToUserID):
		recipient = *st.ToUserID
	}
	notify(ctx, q, notifyParams{UserID: recipient, Type: typ, ActorID: &actor, TripID: &trip.ID, SubjectID: &st.ID})
}

// Confirm marks a pending or disputed settlement completed. Allowed for the receiver, or the trip
// owner when the receiver can't answer; a pool contribution only by the collector.
func (s *SettlementService) Confirm(ctx context.Context, tripID, settlementID, userID uuid.UUID) error {
	role, _, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	st, err := s.q.GetSettlement(ctx, settlementID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("settlement not found")
		}
		return apperror.FromDB(err)
	}
	if st.TripID != tripID {
		return apperror.NotFound("settlement not found")
	}
	if st.Status != "pending" && st.Status != "disputed" {
		return apperror.Conflict("this settlement is already confirmed")
	}
	if !mayAnswer(ctx, s.q, tripID, role, userID, st.ToUserID, st.Kind) {
		if st.Kind == "contribution" {
			return apperror.Forbidden("only the collector can confirm payments into the pool")
		}
		return apperror.Forbidden("only the person who got the money can confirm this")
	}
	if err := s.q.ConfirmSettlement(ctx, settlementID); err != nil {
		return apperror.FromDB(err)
	}
	// The payer learns their money was counted (not when they confirm it themselves).
	if st.FromUserID != nil {
		notify(ctx, s.q, notifyParams{UserID: *st.FromUserID, Type: "settlement_confirmed", ActorID: &userID, TripID: &tripID, SubjectID: &st.ID})
	}
	afterRepayment(ctx, s.q, tripID)
	return nil
}

// loadSettlement fetches a settlement of this trip, or 404.
func (s *SettlementService) loadSettlement(ctx context.Context, tripID, settlementID uuid.UUID) (models.Settlement, error) {
	st, err := s.q.GetSettlement(ctx, settlementID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return st, apperror.NotFound("settlement not found")
		}
		return st, apperror.FromDB(err)
	}
	if st.TripID != tripID {
		return st, apperror.NotFound("settlement not found")
	}
	return st, nil
}

// Dispute marks a pending settlement "not received": it stays, doesn't count, and the
// payer is told. Allowed for whoever may confirm it.
func (s *SettlementService) Dispute(ctx context.Context, tripID, settlementID, userID uuid.UUID) error {
	role, _, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	st, err := s.loadSettlement(ctx, tripID, settlementID)
	if err != nil {
		return err
	}
	if st.Status != "pending" {
		return apperror.Conflict("only a payment waiting to be confirmed can be marked not received")
	}
	if !mayAnswer(ctx, s.q, tripID, role, userID, st.ToUserID, st.Kind) {
		return apperror.Forbidden("only the person who got the money can say it didn't arrive")
	}
	if n, err := s.q.SetSettlementStatus(ctx, models.SetSettlementStatusParams{ID: st.ID, FromStatus: "pending", ToStatus: "disputed"}); err != nil {
		return apperror.FromDB(err)
	} else if n == 0 {
		return apperror.Conflict("this payment was answered in the meantime")
	}
	if st.FromUserID != nil {
		notify(ctx, s.q, notifyParams{UserID: *st.FromUserID, Type: "settlement_disputed", ActorID: &userID, TripID: &tripID, SubjectID: &st.ID})
	}
	return nil
}

// Reask puts a disputed settlement back to pending and asks the receiver again. Allowed
// for the payer and for whoever recorded it.
func (s *SettlementService) Reask(ctx context.Context, tripID, settlementID, userID uuid.UUID) error {
	_, trip, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	st, err := s.loadSettlement(ctx, tripID, settlementID)
	if err != nil {
		return err
	}
	if st.Status != "disputed" {
		return apperror.Conflict("only a payment marked not received can be asked about again")
	}
	if st.RecordedBy != userID && (st.FromUserID == nil || *st.FromUserID != userID) {
		return apperror.Forbidden("only the payer or whoever recorded it can ask again")
	}
	if n, err := s.q.SetSettlementStatus(ctx, models.SetSettlementStatusParams{ID: st.ID, FromStatus: "disputed", ToStatus: "pending"}); err != nil {
		return apperror.FromDB(err)
	} else if n == 0 {
		return apperror.Conflict("this payment was answered in the meantime")
	}
	notifyPending(ctx, s.q, trip, st, userID)
	return nil
}

func (s *SettlementService) Delete(ctx context.Context, tripID, settlementID, userID uuid.UUID) error {
	role, trip, err := requireContributor(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	st, err := s.q.GetSettlement(ctx, settlementID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("settlement not found")
		}
		return apperror.FromDB(err)
	}
	if st.TripID != tripID {
		return apperror.NotFound("settlement not found")
	}
	if st.Kind == "contribution" {
		// Pool payments are the collector's to manage, whoever recorded them.
		if st.ToUserID == nil || *st.ToUserID != userID {
			return apperror.Forbidden("only the collector can delete payments into the pool")
		}
	} else if !canModify(role, st.RecordedBy, userID) {
		return apperror.Forbidden("you can only delete settlements you recorded")
	}
	return inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		if err := qtx.DeleteSettlement(ctx, settlementID); err != nil {
			return nil, apperror.FromDB(err)
		}
		cur := trip.Currency
		return &activity{TripID: tripID, Action: "deleted", SubjectType: "settlement", SubjectID: &st.ID,
			Data: eventData{Title: "settlement", Amount: &st.Amount, Currency: &cur}}, nil
	})
}
