package services

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

type ParticipantService struct {
	q   *models.Queries
	db  *pgxpool.Pool
	log *zap.Logger
}

func NewParticipantService() *ParticipantService {
	return &ParticipantService{q: models.New(db.Client), db: db.Client, log: zap.L().Named("ParticipantService")}
}

func validRole(r string) bool { return r == RoleCollaborator || r == RoleViewer }

// participantTitle names a member for the activity feed: their user name, else
// the pending invite email.
func participantTitle(ctx context.Context, q *models.Queries, p models.TripParticipant) string {
	if p.UserID != nil {
		if u, err := q.GetUserByID(ctx, *p.UserID); err == nil {
			return u.Name
		}
	}
	if p.InvitedEmail != nil {
		return *p.InvitedEmail
	}
	return "member"
}

// Invite adds a pending collaborator/viewer, by existing user or by email.
// Only the owner may invite (req 3.5). Access is granted only once accepted.
func (s *ParticipantService) Invite(ctx context.Context, tripID, userID uuid.UUID, in types.InviteInput) (*models.TripParticipant, error) {
	trip, err := requireOwner(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	if !validRole(in.Role) {
		return nil, apperror.UnprocessableEntity("role must be 'collaborator' or 'viewer'")
	}
	byUser := in.UserID != nil
	byEmail := in.InvitedEmail != nil && strings.TrimSpace(*in.InvitedEmail) != ""
	if byUser == byEmail {
		return nil, apperror.UnprocessableEntity("provide exactly one of user_id or invited_email")
	}
	if byUser && *in.UserID == trip.OwnerID {
		return nil, apperror.BadRequest("the owner already has access")
	}
	if byEmail {
		if owner, err := s.q.GetUserByID(ctx, trip.OwnerID); err == nil && strings.EqualFold(owner.Email, strings.TrimSpace(*in.InvitedEmail)) {
			return nil, apperror.BadRequest("the owner already has access")
		}
	}

	token := uuid.NewString()
	var created models.TripParticipant
	err = inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		var p models.TripParticipant
		var err error
		if byUser {
			// Someone removed earlier, or who declined, can be invited again.
			p, err = qtx.InviteUserParticipant(ctx, models.InviteUserParticipantParams{
				TripID: tripID, UserID: in.UserID, Role: in.Role, InviteToken: &token,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, apperror.Conflict("they're already invited to or on this trip")
			}
		} else {
			email := strings.ToLower(strings.TrimSpace(*in.InvitedEmail))
			p, err = qtx.InsertParticipant(ctx, models.InsertParticipantParams{
				TripID: tripID, Role: in.Role, Status: "pending", InviteToken: &token, InvitedEmail: &email,
			})
		}
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		created = p
		return &activity{TripID: tripID, Action: "created", SubjectType: "participant", SubjectID: p.UserID,
			Data: eventData{Title: participantTitle(ctx, qtx, p)}}, nil
	})
	if err != nil {
		return nil, err
	}
	// Tell them in the app, so the owner needn't send the link: the invitee, or the
	// account that already uses the invited email.
	invitee := created.UserID
	if invitee == nil && created.InvitedEmail != nil {
		if u, err := s.q.GetUserByEmail(ctx, *created.InvitedEmail); err == nil && u.ID != trip.OwnerID {
			invitee = &u.ID
		}
	}
	if invitee != nil {
		notify(ctx, s.q, notifyParams{UserID: *invitee, Type: "trip_invite", ActorID: &userID, TripID: &tripID, SubjectID: &created.ID})
	}
	return &created, nil
}

// MyInvites lists pending invitations addressed to the caller, by their account
// or by their email, newest first, with the token to accept or decline them.
func (s *ParticipantService) MyInvites(ctx context.Context, userID uuid.UUID) (*types.MyInvitesResponse, error) {
	me, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	uid := userID
	rows, err := s.q.ListMyInvites(ctx, models.ListMyInvitesParams{UserID: &uid, Email: strings.ToLower(me.Email)})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	blocked, err := blockedSet(ctx, s.q, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	invites := make([]types.MyInvite, 0, len(rows))
	for _, r := range rows {
		if r.InviteToken == nil || blocked[r.OwnerID] {
			continue
		}
		invites = append(invites, types.MyInvite{
			ID: r.ID, Token: *r.InviteToken, Role: r.Role, CreatedAt: r.CreatedAt,
			Trip: types.MyInviteTrip{
				ID: r.TripID, Title: r.TripTitle, CoverImage: r.TripCoverImage,
				StartDate: types.DateFromPtr(r.TripStartDate), EndDate: types.DateFromPtr(r.TripEndDate),
			},
			InvitedBy: brief(r.OwnerID, r.OwnerName, r.OwnerPhotoUrl),
		})
	}
	return &types.MyInvitesResponse{Invites: invites}, nil
}

// Decline turns down a pending invitation. The row is removed, so the owner can
// invite them again later. An invitation addressed to a registered user can only
// be declined by that user; one sent by email by whoever holds its token.
func (s *ParticipantService) Decline(ctx context.Context, userID uuid.UUID, token string) error {
	if strings.TrimSpace(token) == "" {
		return apperror.BadRequest("invite token is required")
	}
	tkn := token
	p, err := s.q.GetParticipantByToken(ctx, &tkn)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("invitation not found")
		}
		return apperror.FromDB(err)
	}
	if p.Status != "pending" {
		return apperror.Conflict("invitation is no longer pending")
	}
	if p.UserID != nil && *p.UserID != userID {
		return apperror.Forbidden("this invitation was addressed to a different user")
	}
	trip, err := s.q.GetTrip(ctx, p.TripID)
	if err != nil {
		return apperror.FromDB(err)
	}
	if err := inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		if err := qtx.DeleteParticipant(ctx, p.ID); err != nil {
			return nil, apperror.FromDB(err)
		}
		return &activity{TripID: p.TripID, Action: "deleted", SubjectType: "participant", SubjectID: p.UserID,
			Data: eventData{Title: participantTitle(ctx, qtx, p)}}, nil
	}); err != nil {
		return err
	}
	notify(ctx, s.q, notifyParams{UserID: trip.OwnerID, Type: "invite_declined", ActorID: &userID, TripID: &p.TripID})
	return nil
}

func (s *ParticipantService) List(ctx context.Context, tripID, userID uuid.UUID) ([]models.ListParticipantsRow, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	rows, err := s.q.ListParticipants(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return rows, nil
}

// Accept consumes an invite token and grants the current user access. An invite
// addressed to a specific registered user can only be accepted by that user.
func (s *ParticipantService) Accept(ctx context.Context, userID uuid.UUID, token string) (*models.TripParticipant, error) {
	if strings.TrimSpace(token) == "" {
		return nil, apperror.BadRequest("invite token is required")
	}
	tkn := token
	existing, err := s.q.GetParticipantByToken(ctx, &tkn)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.NotFound("invitation not found")
		}
		return nil, apperror.FromDB(err)
	}
	if existing.Status != "pending" {
		return nil, apperror.Conflict("invitation is no longer pending")
	}
	if existing.UserID != nil && *existing.UserID != userID {
		return nil, apperror.Forbidden("this invitation was addressed to a different user")
	}
	// The owner already runs the trip; accepting would list it twice, once as shared.
	if trip, err := s.q.GetTrip(ctx, existing.TripID); err != nil {
		return nil, apperror.FromDB(err)
	} else if trip.OwnerID == userID {
		return nil, apperror.Conflict("you're the organiser of this trip")
	}
	uid := userID
	var accepted models.TripParticipant
	err = inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		p, err := qtx.AcceptInvite(ctx, models.AcceptInviteParams{UserID: &uid, InviteToken: &tkn})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		accepted = p
		return &activity{TripID: p.TripID, Action: "updated", SubjectType: "participant", SubjectID: &userID,
			Data: eventData{Title: participantTitle(ctx, qtx, p)}}, nil
	})
	if err != nil {
		return nil, err
	}
	if trip, err := s.q.GetTrip(ctx, accepted.TripID); err == nil {
		notify(ctx, s.q, notifyParams{UserID: trip.OwnerID, Type: "invite_accepted", ActorID: &userID, TripID: &accepted.TripID})
	}
	return &accepted, nil
}

func (s *ParticipantService) ChangeRole(ctx context.Context, tripID, participantID, userID uuid.UUID, role string) error {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return err
	}
	if !validRole(role) {
		return apperror.UnprocessableEntity("role must be 'collaborator' or 'viewer'")
	}
	p, err := s.participantInTrip(ctx, participantID, tripID)
	if err != nil {
		return err
	}
	return inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		if err := qtx.UpdateParticipantRole(ctx, models.UpdateParticipantRoleParams{
			Role: role, ID: participantID, TripID: tripID,
		}); err != nil {
			return nil, apperror.FromDB(err)
		}
		return &activity{TripID: tripID, Action: "updated", SubjectType: "participant", SubjectID: p.UserID,
			Data: eventData{Title: participantTitle(ctx, qtx, p)}}, nil
	})
}

// participantInTrip loads a participant and confirms it belongs to the trip.
func (s *ParticipantService) participantInTrip(ctx context.Context, participantID, tripID uuid.UUID) (models.TripParticipant, error) {
	p, err := s.q.GetParticipant(ctx, participantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return p, apperror.NotFound("participant not found")
		}
		return p, apperror.FromDB(err)
	}
	if p.TripID != tripID {
		return p, apperror.NotFound("participant not found")
	}
	return p, nil
}

// Remove revokes a participant's access while keeping their historical
// attribution and financial records intact (rule 9).
func (s *ParticipantService) Remove(ctx context.Context, tripID, participantID, userID uuid.UUID) error {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return err
	}
	p, err := s.participantInTrip(ctx, participantID, tripID)
	if err != nil {
		return err
	}
	return inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		if err := qtx.SetParticipantStatus(ctx, models.SetParticipantStatusParams{
			Status: "revoked", ID: participantID, TripID: tripID,
		}); err != nil {
			return nil, apperror.FromDB(err)
		}
		return &activity{TripID: tripID, Action: "deleted", SubjectType: "participant", SubjectID: p.UserID,
			Data: eventData{Title: participantTitle(ctx, qtx, p)}}, nil
	})
}

// Replace hands a member's money records on this trip to another account, for
// someone who rejoined with a new account: the expenses they paid, their shares
// (added together where both accounts share one cost), repayments and the pool
// collector role. The old account is then removed from the trip. Owner only; all
// or nothing. Balances stay the same, only who holds them changes.
func (s *ParticipantService) Replace(ctx context.Context, tripID, participantID, userID, toUserID uuid.UUID) (*types.ReplaceMemberResult, error) {
	trip, err := requireOwner(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	p, err := s.participantInTrip(ctx, participantID, tripID)
	if err != nil {
		return nil, err
	}
	if p.UserID == nil || p.Status == "pending" {
		return nil, apperror.BadRequest("they haven't joined this trip, so there's nothing to move")
	}
	from := *p.UserID
	if from == toUserID {
		return nil, apperror.BadRequest("choose a different account to move their records to")
	}
	if toUserID != trip.OwnerID {
		to, err := s.q.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: tripID, UserID: &toUserID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && to.Status != "accepted") {
			return nil, apperror.BadRequest("the new account must be on this trip")
		}
		if err != nil {
			return nil, apperror.FromDB(err)
		}
	}

	f, t := &from, &toUserID
	res := &types.ReplaceMemberResult{}
	err = inTx(ctx, s.db, s.q, userID, func(qtx *models.Queries) (*activity, error) {
		n, err := qtx.CountTripMoneyRows(ctx, models.CountTripMoneyRowsParams{TripID: tripID, UserID: f})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		res.ExpensesPaid, res.Shares, res.Settlements, res.PoolCollector = n.Paid, n.Shares, n.Settlements, n.Pools > 0

		steps := []func() error{
			func() error {
				return qtx.ReplaceExpensePayer(ctx, models.ReplaceExpensePayerParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() error {
				return qtx.MarkSharedByBothCustom(ctx, models.MarkSharedByBothCustomParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() error {
				return qtx.AddSharesSharedByBoth(ctx, models.AddSharesSharedByBothParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() error {
				return qtx.DeleteSharesSharedByBoth(ctx, models.DeleteSharesSharedByBothParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() error {
				return qtx.MoveShares(ctx, models.MoveSharesParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() error {
				return qtx.MoveSettlementsFrom(ctx, models.MoveSettlementsFromParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() error {
				return qtx.MoveSettlementsTo(ctx, models.MoveSettlementsToParams{TripID: tripID, FromUserID: f, ToUserID: t})
			},
			func() (err error) {
				res.SettlementsRemoved, err = qtx.DeleteSelfSettlements(ctx, models.DeleteSelfSettlementsParams{TripID: tripID, UserID: t})
				return err
			},
			func() error {
				return qtx.MovePoolCollector(ctx, models.MovePoolCollectorParams{TripID: tripID, FromUserID: from, ToUserID: toUserID})
			},
			func() error {
				return qtx.SetParticipantStatus(ctx, models.SetParticipantStatusParams{Status: "revoked", ID: participantID, TripID: tripID})
			},
		}
		for _, step := range steps {
			if err := step(); err != nil {
				return nil, apperror.FromDB(err)
			}
		}
		toName := "another account"
		if u, err := qtx.GetUserByID(ctx, toUserID); err == nil {
			toName = u.Name
		}
		return &activity{TripID: tripID, Action: "updated", SubjectType: "participant", SubjectID: p.UserID,
			Data: eventData{Title: participantTitle(ctx, qtx, p) + " → " + toName}}, nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
