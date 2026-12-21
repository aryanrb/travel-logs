package services

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

const (
	appealWait    = 48 * time.Hour
	appealMaxBody = 2000
	rejectMaxNote = 500
)

type AppealService struct {
	q   *models.Queries
	log *zap.Logger
}

func NewAppealService() *AppealService {
	return &AppealService{q: models.New(db.Client), log: zap.L().Named("AppealService")}
}

// currentAppeal is the newest appeal made during the current restriction.
func (s *AppealService) currentAppeal(ctx context.Context, u models.User) (*models.Appeal, error) {
	if u.RestrictedAt == nil {
		return nil, nil
	}
	a, err := s.q.LatestAppealSince(ctx, models.LatestAppealSinceParams{UserID: u.ID, Since: *u.RestrictedAt})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, apperror.FromDB(err)
	}
	return &a, nil
}

// waitUntil is when the user may appeal again after a rejection; nil when no wait applies.
func waitUntil(a *models.Appeal) *time.Time {
	if a == nil || a.Status != "rejected" || a.HandledAt == nil {
		return nil
	}
	t := a.HandledAt.Add(appealWait)
	if !t.After(time.Now()) {
		return nil
	}
	return &t
}

func (s *AppealService) MyRestriction(ctx context.Context, userID uuid.UUID) (*types.Restriction, error) {
	u, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	if u.AccountStatus == "active" {
		return nil, nil
	}
	r := &types.Restriction{Status: u.AccountStatus, Note: u.RestrictionNote}
	if u.RestrictionReason != nil {
		r.Reason = *u.RestrictionReason
	}
	if u.RestrictedAt != nil {
		r.Since = *u.RestrictedAt
	}
	if u.RestrictionReportID != nil {
		if r.Subject, err = s.subject(ctx, *u.RestrictionReportID); err != nil {
			return nil, err
		}
	}
	if u.AccountStatus != "suspended" {
		return r, nil
	}
	a, err := s.currentAppeal(ctx, u)
	if err != nil {
		return nil, err
	}
	if a != nil {
		r.Appeal = &types.MyAppeal{Status: a.Status, CreatedAt: a.CreatedAt, ResponseNote: a.ResponseNote, HandledAt: a.HandledAt}
	}
	r.CanAppealAt = waitUntil(a)
	r.CanAppeal = (a == nil || a.Status != "pending") && r.CanAppealAt == nil
	return r, nil
}

// subject describes what the restriction was about, never who reported it.
func (s *AppealService) subject(ctx context.Context, reportID uuid.UUID) (*types.RestrictionSubject, error) {
	rep, err := s.q.GetReport(ctx, reportID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, apperror.FromDB(err)
	}
	switch rep.SubjectType {
	case "trip":
		t, err := s.q.GetTrip(ctx, rep.SubjectID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, apperror.FromDB(err)
		}
		id := t.ID
		return &types.RestrictionSubject{Type: "trip", ID: t.ID, TripID: &id, Title: &t.Title}, nil
	case "comment":
		c, err := s.q.GetComment(ctx, rep.SubjectID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, apperror.FromDB(err)
		}
		return &types.RestrictionSubject{Type: "comment", ID: c.ID, TripID: &c.TripID, Body: &c.Body}, nil
	}
	return nil, nil
}

func (s *AppealService) Submit(ctx context.Context, userID uuid.UUID, in types.AppealInput) error {
	u, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return apperror.FromDB(err)
	}
	if u.AccountStatus != "suspended" {
		return apperror.UnprocessableEntity("Only a suspended account can appeal.")
	}
	n := utf8.RuneCountInString(in.Body)
	if n < 1 || n > appealMaxBody {
		return apperror.UnprocessableEntity("body must be 1 to 2000 characters")
	}
	a, err := s.currentAppeal(ctx, u)
	if err != nil {
		return err
	}
	if a != nil && a.Status == "pending" {
		return apperror.Conflict("You already have an appeal waiting.")
	}
	if at := waitUntil(a); at != nil {
		return apperror.UnprocessableEntity("You can appeal again on " + at.UTC().Format("Jan 2, 2006") + ".")
	}
	if _, err := s.q.InsertAppeal(ctx, models.InsertAppealParams{UserID: userID, Body: in.Body}); err != nil {
		// The partial unique index catches a concurrent second pending appeal.
		mapped := apperror.FromDB(err)
		var ae *apperror.Error
		if errors.As(mapped, &ae) && ae.Status() == 409 {
			return apperror.Conflict("You already have an appeal waiting.")
		}
		return mapped
	}
	return nil
}

func (s *ModerationService) ListAppeals(ctx context.Context) ([]types.ModAppeal, error) {
	rows, err := s.q.ListPendingAppeals(ctx)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := make([]types.ModAppeal, 0, len(rows))
	for _, r := range rows {
		u, err := s.q.GetUserByID(ctx, r.UserID)
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		hist, err := s.History(ctx, r.UserID)
		if err != nil {
			return nil, err
		}
		out = append(out, types.ModAppeal{
			ID: r.ID, User: modPerson(u), Body: r.Body, CreatedAt: r.CreatedAt,
			Reason: u.RestrictionReason, Note: u.RestrictionNote, History: hist,
		})
	}
	return out, nil
}

func (s *ModerationService) RejectAppeal(ctx context.Context, moderatorID, appealID uuid.UUID, in types.RejectAppealInput) error {
	n := utf8.RuneCountInString(in.Note)
	if n < 1 || n > rejectMaxNote {
		return apperror.UnprocessableEntity("note must be 1 to 500 characters")
	}
	return s.inTx(ctx, func(q *models.Queries) error {
		a, err := q.GetAppeal(ctx, appealID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperror.NotFound("Appeal not found")
			}
			return apperror.FromDB(err)
		}
		rows, err := q.DecideAppeal(ctx, models.DecideAppealParams{Status: "rejected", HandledBy: moderatorID, ResponseNote: &in.Note, ID: appealID})
		if err != nil {
			return apperror.FromDB(err)
		}
		if rows == 0 {
			return apperror.Conflict("This appeal was already decided.")
		}
		if err := q.InsertModerationAction(ctx, models.InsertModerationActionParams{
			UserID: a.UserID, ModeratorID: &moderatorID, Action: "appeal_rejected", Note: &in.Note,
		}); err != nil {
			return apperror.FromDB(err)
		}
		return nil
	})
}
