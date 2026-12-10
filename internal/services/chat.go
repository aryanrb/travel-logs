package services

import (
	"context"
	"errors"
	"strings"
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

const (
	chatPageSize = 50
	chatMaxLen   = 2000
	// How far back a device's "written at" time is believed; older or future times are dropped.
	chatWrittenWindow = 7 * 24 * time.Hour
)

// ChatService is each trip's group chat: everyone with access to the trip reads and posts.
type ChatService struct {
	q   *models.Queries
	db  *pgxpool.Pool
	log *zap.Logger
}

func NewChatService() *ChatService {
	return &ChatService{q: models.New(db.Client), db: db.Client, log: zap.L().Named("ChatService")}
}

// chatRow is the shape shared by the three list queries.
type chatRow = models.ListChatAfterRow

func toChatMessage(r chatRow) types.ChatMessage {
	name := "Former member"
	if r.UserName != nil {
		name = *r.UserName
	}
	return types.ChatMessage{
		ID: r.ID, Seq: r.Seq, Kind: r.Kind,
		User: types.ChatUser{ID: r.UserID, Name: name, PhotoURL: r.UserPhotoUrl},
		Body: r.Body, ClientID: r.ClientID, WrittenAt: r.WrittenAt, CreatedAt: r.CreatedAt,
		Deleted: r.DeletedAt != nil,
	}
}

// List returns the poll (after: everything newer, tombstones included), an older page (before),
// or the latest page (neither). Messages are oldest first.
func (s *ChatService) List(ctx context.Context, tripID, userID uuid.UUID, after, before *int64) (*types.ChatPage, error) {
	if after != nil && before != nil {
		return nil, apperror.UnprocessableEntity("use either after or before, not both")
	}
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	var rows []chatRow
	switch {
	case after != nil:
		got, err := s.q.ListChatAfter(ctx, models.ListChatAfterParams{TripID: tripID, After: *after})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		rows = got
	case before != nil:
		got, err := s.q.ListChatBefore(ctx, models.ListChatBeforeParams{TripID: tripID, Before: *before, Lim: chatPageSize})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		for i := len(got) - 1; i >= 0; i-- {
			rows = append(rows, chatRow(got[i]))
		}
	default:
		got, err := s.q.ListChatLatest(ctx, models.ListChatLatestParams{TripID: tripID, Lim: chatPageSize})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		for i := len(got) - 1; i >= 0; i-- {
			rows = append(rows, chatRow(got[i]))
		}
	}

	page := &types.ChatPage{Messages: make([]types.ChatMessage, 0, len(rows))}
	for _, r := range rows {
		page.Messages = append(page.Messages, toChatMessage(r))
	}
	if after == nil && len(rows) > 0 {
		more, err := s.q.ChatHasBefore(ctx, models.ChatHasBeforeParams{TripID: tripID, Before: rows[0].Seq})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		page.HasMore = more
	}
	return page, nil
}

// Post adds a message. A repeated client_id returns the message already stored for it.
func (s *ChatService) Post(ctx context.Context, tripID, userID uuid.UUID, in types.ChatPostInput) (*types.ChatMessage, error) {
	_, trip, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	if trip.ArchivedAt != nil {
		return nil, apperror.Forbidden("This trip is archived.")
	}
	body := strings.TrimSpace(in.Body)
	if n := utf8.RuneCountInString(body); n == 0 || n > chatMaxLen {
		return nil, apperror.UnprocessableEntity("a message must be 1 to 2000 characters")
	}
	written := in.WrittenAt
	if now := time.Now(); written != nil && (written.Before(now.Add(-chatWrittenWindow)) || written.After(now.Add(time.Minute))) {
		written = nil
	}

	uid := userID
	m, err := s.q.InsertChatMessage(ctx, models.InsertChatMessageParams{
		TripID: tripID, UserID: &uid, Body: body, ClientID: in.ClientID, WrittenAt: written,
	})
	if errors.Is(err, pgx.ErrNoRows) && in.ClientID != nil {
		m, err = s.q.GetChatMessageByClientID(ctx, models.GetChatMessageByClientIDParams{TripID: tripID, ClientID: in.ClientID})
	}
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	u, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	msg := toChatMessage(chatRow{
		ID: m.ID, Seq: m.Seq, TripID: m.TripID, UserID: m.UserID, Kind: m.Kind, Body: m.Body,
		ClientID: m.ClientID, WrittenAt: m.WrittenAt, CreatedAt: m.CreatedAt, DeletedAt: m.DeletedAt,
		UserName: &u.Name, UserPhotoUrl: u.PhotoUrl,
	})
	return &msg, nil
}

// Delete removes a message for everyone: the author's own, or any as the trip owner.
func (s *ChatService) Delete(ctx context.Context, tripID, messageID, userID uuid.UUID) error {
	role, _, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	m, err := s.q.GetChatMessage(ctx, messageID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return apperror.NotFound("message not found")
		}
		return apperror.FromDB(err)
	}
	if m.TripID != tripID || m.DeletedAt != nil || m.Kind != "text" {
		return apperror.NotFound("message not found")
	}
	if role != RoleOwner && (m.UserID == nil || *m.UserID != userID) {
		return apperror.Forbidden("you can only delete your own messages")
	}
	return apperror.FromDBOrNil(s.q.SoftDeleteChatMessage(ctx, messageID))
}

// MarkRead records how far the user has read; it never moves backwards.
func (s *ChatService) MarkRead(ctx context.Context, tripID, userID uuid.UUID, seq int64) error {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return err
	}
	return apperror.FromDBOrNil(s.q.MarkChatRead(ctx, models.MarkChatReadParams{TripID: tripID, UserID: userID, Seq: seq}))
}

// Unread counts others' messages since the user last read. Callers check access.
func (s *ChatService) Unread(ctx context.Context, tripID, userID uuid.UUID) (int, error) {
	n, err := s.q.ChatUnread(ctx, models.ChatUnreadParams{TripID: tripID, UserID: userID})
	if err != nil {
		return 0, apperror.FromDB(err)
	}
	return int(n), nil
}
