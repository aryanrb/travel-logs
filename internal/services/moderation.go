package services

import (
	"context"
	"errors"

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
	return types.ModPerson{ID: u.ID, Name: u.Name, Email: u.Email, Suspended: u.SuspendedAt != nil, IsModerator: u.IsModerator}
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
