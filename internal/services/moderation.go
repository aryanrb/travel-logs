package services

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

const reportListLimit = 100

type ModerationService struct {
	q   *models.Queries
	db  *pgxpool.Pool
	log *zap.Logger
}

func NewModerationService() *ModerationService {
	return &ModerationService{q: models.New(db.Client), db: db.Client, log: zap.L().Named("ModerationService")}
}

func modPerson(u models.User) types.ModPerson {
	return types.ModPerson{ID: u.ID, Name: u.Name, Email: u.Email, Status: u.AccountStatus, IsModerator: u.IsModerator}
}

// person loads a user; a missing user yields nil.
func (s *ModerationService) person(ctx context.Context, id uuid.UUID) (*types.ModPerson, error) {
	u, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, apperror.FromDB(err)
	}
	p := modPerson(u)
	return &p, nil
}

// subject loads what a report points at; nil when it no longer exists.
func (s *ModerationService) subject(ctx context.Context, typ string, id uuid.UUID) (*types.ModSubject, error) {
	switch typ {
	case "trip":
		t, err := s.q.GetTrip(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, apperror.FromDB(err)
		}
		p, err := s.person(ctx, t.OwnerID)
		if err != nil {
			return nil, err
		}
		return &types.ModSubject{Title: &t.Title, IsPublic: &t.IsPublic, Person: p}, nil
	case "comment":
		c, err := s.q.GetComment(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, nil
			}
			return nil, apperror.FromDB(err)
		}
		p, err := s.person(ctx, c.AuthorID)
		if err != nil {
			return nil, err
		}
		return &types.ModSubject{Body: &c.Body, TripID: &c.TripID, Person: p}, nil
	case "user":
		p, err := s.person(ctx, id)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, nil
		}
		return &types.ModSubject{Person: p}, nil
	}
	return nil, nil
}

func (s *ModerationService) ListReports(ctx context.Context, status string) ([]types.ModReport, error) {
	var rows []models.Report
	var err error
	switch status {
	case "open":
		rows, err = s.q.ListReports(ctx, models.ListReportsParams{Status: "open", Lim: reportListLimit})
	case "closed":
		rows, err = s.q.ListClosedReports(ctx, reportListLimit)
	default:
		return nil, apperror.UnprocessableEntity("status must be open or closed")
	}
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := make([]types.ModReport, 0, len(rows))
	for _, r := range rows {
		m := types.ModReport{
			ID: r.ID, SubjectType: r.SubjectType, SubjectID: r.SubjectID, Reason: r.Reason,
			Details: r.Details, Status: r.Status, CreatedAt: r.CreatedAt, HandledAt: r.HandledAt,
		}
		rep, err := s.person(ctx, r.ReporterID)
		if err != nil {
			return nil, err
		}
		if rep != nil {
			m.Reporter = *rep
		}
		if m.Subject, err = s.subject(ctx, r.SubjectType, r.SubjectID); err != nil {
			return nil, err
		}
		if r.HandledBy != nil {
			if m.HandledBy, err = s.person(ctx, *r.HandledBy); err != nil {
				return nil, err
			}
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *ModerationService) Resolve(ctx context.Context, moderatorID, reportID uuid.UUID, in types.ResolveReportInput) error {
	if in.Status != "dismissed" {
		return apperror.UnprocessableEntity("status must be dismissed")
	}
	if _, err := s.q.GetReport(ctx, reportID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("Report not found")
		}
		return apperror.FromDB(err)
	}
	n, err := s.q.SetReportStatus(ctx, models.SetReportStatusParams{Status: in.Status, HandledBy: moderatorID, ID: reportID})
	if err != nil {
		return apperror.FromDB(err)
	}
	if n == 0 {
		return apperror.Conflict("This report was already handled.")
	}
	return nil
}

// inTx runs fn in one transaction.
func (s *ModerationService) inTx(ctx context.Context, fn func(q *models.Queries) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return apperror.FromDB(err)
	}
	defer tx.Rollback(ctx)
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return apperror.FromDB(err)
	}
	return nil
}

func (s *ModerationService) UnpublishTrip(ctx context.Context, moderatorID, tripID uuid.UUID) error {
	return s.inTx(ctx, func(q *models.Queries) error {
		if _, err := q.GetTrip(ctx, tripID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperror.NotFound("Trip not found")
			}
			return apperror.FromDB(err)
		}
		if err := q.UnpublishTrip(ctx, tripID); err != nil {
			return apperror.FromDB(err)
		}
		return s.actionReports(ctx, q, moderatorID, "trip", tripID)
	})
}

func (s *ModerationService) DeleteComment(ctx context.Context, moderatorID, commentID uuid.UUID) error {
	return s.inTx(ctx, func(q *models.Queries) error {
		if _, err := q.GetComment(ctx, commentID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperror.NotFound("Comment not found")
			}
			return apperror.FromDB(err)
		}
		if err := q.DeleteComment(ctx, commentID); err != nil {
			return apperror.FromDB(err)
		}
		return s.actionReports(ctx, q, moderatorID, "comment", commentID)
	})
}

func (s *ModerationService) actionReports(ctx context.Context, q *models.Queries, moderatorID uuid.UUID, typ string, id uuid.UUID) error {
	if err := q.ActionReportsForSubject(ctx, models.ActionReportsForSubjectParams{HandledBy: moderatorID, SubjectType: typ, SubjectID: id}); err != nil {
		return apperror.FromDB(err)
	}
	return nil
}

func validRestrictInput(in types.RestrictInput) error {
	switch in.Reason {
	case "spam", "harassment", "inappropriate", "misleading", "other":
	default:
		return apperror.UnprocessableEntity("reason must be spam, harassment, inappropriate, misleading or other")
	}
	if in.Note != nil && utf8.RuneCountInString(*in.Note) > 500 {
		return apperror.UnprocessableEntity("note must be 500 characters or fewer")
	}
	return nil
}

// restrict validates and applies a suspension or ban in one transaction.
func (s *ModerationService) restrict(ctx context.Context, moderatorID, userID uuid.UUID, in types.RestrictInput, status string) error {
	if err := validRestrictInput(in); err != nil {
		return err
	}
	return s.inTx(ctx, func(q *models.Queries) error {
		cur, err := q.GetUserStatus(ctx, userID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperror.NotFound("User not found")
			}
			return apperror.FromDB(err)
		}
		if userID == moderatorID || cur.IsModerator {
			return apperror.UnprocessableEntity("Moderators can't be suspended or banned here.")
		}
		if cur.AccountStatus == "banned" {
			if status == "banned" {
				return apperror.Conflict("This account is already banned.")
			}
			return apperror.Conflict("This account is banned.")
		}
		if err := q.SetUserRestriction(ctx, models.SetUserRestrictionParams{
			AccountStatus: status, RestrictedBy: &moderatorID, RestrictionReason: &in.Reason,
			RestrictionNote: in.Note, RestrictionReportID: in.ReportID, ID: userID,
		}); err != nil {
			return apperror.FromDB(err)
		}
		if status == "banned" {
			if err := q.ClosePendingAppeals(ctx, models.ClosePendingAppealsParams{Status: "closed", HandledBy: moderatorID, UserID: userID}); err != nil {
				return apperror.FromDB(err)
			}
		}
		action := "suspended"
		if status == "banned" {
			action = "banned"
		}
		if err := q.InsertModerationAction(ctx, models.InsertModerationActionParams{
			UserID: userID, ModeratorID: &moderatorID, Action: action, Reason: &in.Reason, Note: in.Note, ReportID: in.ReportID,
		}); err != nil {
			return apperror.FromDB(err)
		}
		return s.actionReports(ctx, q, moderatorID, "user", userID)
	})
}

func (s *ModerationService) Suspend(ctx context.Context, moderatorID, userID uuid.UUID, in types.RestrictInput) error {
	return s.restrict(ctx, moderatorID, userID, in, "suspended")
}

func (s *ModerationService) Ban(ctx context.Context, moderatorID, userID uuid.UUID, in types.RestrictInput) error {
	return s.restrict(ctx, moderatorID, userID, in, "banned")
}

// lift returns a user to active from the required status and writes the action row.
func (s *ModerationService) lift(ctx context.Context, moderatorID, userID uuid.UUID, from, action, msg string) error {
	return s.inTx(ctx, func(q *models.Queries) error {
		cur, err := q.GetUserStatus(ctx, userID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperror.NotFound("User not found")
			}
			return apperror.FromDB(err)
		}
		if cur.AccountStatus != from {
			return apperror.Conflict(msg)
		}
		if err := q.SetUserRestriction(ctx, models.SetUserRestrictionParams{AccountStatus: "active", ID: userID}); err != nil {
			return apperror.FromDB(err)
		}
		if from == "suspended" {
			n, err := q.AcceptPendingAppeals(ctx, models.AcceptPendingAppealsParams{HandledBy: moderatorID, UserID: userID})
			if err != nil {
				return apperror.FromDB(err)
			}
			if n > 0 {
				action = "appeal_accepted"
			}
		}
		if err := q.InsertModerationAction(ctx, models.InsertModerationActionParams{UserID: userID, ModeratorID: &moderatorID, Action: action}); err != nil {
			return apperror.FromDB(err)
		}
		return nil
	})
}

func (s *ModerationService) Lift(ctx context.Context, moderatorID, userID uuid.UUID) error {
	return s.lift(ctx, moderatorID, userID, "suspended", "lifted", "This account isn't suspended.")
}

func (s *ModerationService) Unban(ctx context.Context, moderatorID, userID uuid.UUID) error {
	return s.lift(ctx, moderatorID, userID, "banned", "unbanned", "This account isn't banned.")
}

func (s *ModerationService) History(ctx context.Context, userID uuid.UUID) ([]types.ModAction, error) {
	rows, err := s.q.ListModerationActions(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := make([]types.ModAction, 0, len(rows))
	for _, r := range rows {
		a := types.ModAction{ID: r.ID, Action: r.Action, Reason: r.Reason, Note: r.Note, ReportID: r.ReportID, CreatedAt: r.CreatedAt}
		if r.ModeratorID != nil {
			if a.Moderator, err = s.person(ctx, *r.ModeratorID); err != nil {
				return nil, err
			}
		}
		out = append(out, a)
	}
	return out, nil
}

const latestPageSize = 30

// Latest lists the newest public trips and comments, including content by
// restricted users, so moderators can still see it. before is an exclusive cursor.
func (s *ModerationService) Latest(ctx context.Context, before *time.Time) (*types.ModLatest, error) {
	trips, err := s.q.ListLatestPublicTrips(ctx, models.ListLatestPublicTripsParams{Before: before, Lim: latestPageSize})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	comments, err := s.q.ListLatestPublicComments(ctx, models.ListLatestPublicCommentsParams{Before: before, Lim: latestPageSize})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := &types.ModLatest{Trips: []types.ModTripItem{}, Comments: []types.ModCommentItem{}}
	for _, t := range trips {
		out.Trips = append(out.Trips, types.ModTripItem{
			ID: t.ID, Title: t.Title, Description: t.Description, CoverImage: t.CoverImage, ChangedAt: t.ChangedAt,
			Owner: types.ModPerson{ID: t.OwnerID, Name: t.OwnerName, Email: t.OwnerEmail, Status: t.OwnerStatus, IsModerator: t.OwnerIsModerator},
		})
	}
	for _, c := range comments {
		out.Comments = append(out.Comments, types.ModCommentItem{
			ID: c.ID, Body: c.Body, TripID: c.TripID, TripTitle: c.TripTitle, ChangedAt: c.ChangedAt,
			Author: types.ModPerson{ID: c.AuthorID, Name: c.AuthorName, Email: c.AuthorEmail, Status: c.AuthorStatus, IsModerator: c.AuthorIsModerator},
		})
	}
	return out, nil
}
