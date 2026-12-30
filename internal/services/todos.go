package services

import (
	"context"
	"errors"
	"strings"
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

const todoMaxLen = 200

// TodoService is each trip's shared to-do list. Everyone on the trip sees it; owners and collaborators
// add and edit items; whoever an item is given to can also tick it off. Giving an item to someone
// tells them (todo_assigned).
type TodoService struct {
	q   *models.Queries
	log *zap.Logger
}

func NewTodoService() *TodoService {
	return &TodoService{q: models.New(db.Client), log: zap.L().Named("TodoService")}
}

func toTodo(r models.ListTodosRow) types.Todo {
	t := types.Todo{
		ID: r.ID, Title: r.Title, DueDate: types.DateFromPtr(r.DueDate), Done: r.DoneAt != nil,
		DoneAt: r.DoneAt, DoneBy: r.DoneBy, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
	}
	if r.AssigneeID != nil {
		name := "Former member"
		if r.AssigneeName != nil {
			name = *r.AssigneeName
		}
		t.Assignee = &types.ChatUser{ID: r.AssigneeID, Name: name, PhotoURL: r.AssigneePhotoUrl}
	}
	return t
}

func (s *TodoService) List(ctx context.Context, tripID, userID uuid.UUID) ([]types.Todo, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	rows, err := s.q.ListTodos(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := make([]types.Todo, len(rows))
	for i, r := range rows {
		out[i] = toTodo(r)
	}
	return out, nil
}

// validate trims the title and checks the assignee is on the trip. keep is an assignee already
// on the item: someone who has since left stays valid, so the item can still be edited.
func (s *TodoService) validate(ctx context.Context, tripID uuid.UUID, in *types.TodoInput, keep *uuid.UUID) error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return apperror.UnprocessableEntity("title is required")
	}
	if utf8.RuneCountInString(in.Title) > todoMaxLen {
		return apperror.UnprocessableEntity("title must be at most 200 characters")
	}
	if in.AssigneeID != nil && (keep == nil || *keep != *in.AssigneeID) {
		ok, err := s.q.IsTripMember(ctx, models.IsTripMemberParams{TripID: tripID, UserID: *in.AssigneeID})
		if err != nil {
			return apperror.FromDB(err)
		}
		if !ok {
			return apperror.UnprocessableEntity("a to-do can only be given to someone on the trip")
		}
	}
	return nil
}

func dueTime(d *types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time()
	return &t
}

func (s *TodoService) Create(ctx context.Context, tripID, userID uuid.UUID, in types.TodoInput) (*types.Todo, error) {
	if _, _, err := requireContributor(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	if err := s.validate(ctx, tripID, &in, nil); err != nil {
		return nil, err
	}
	uid := userID
	row, err := s.q.InsertTodo(ctx, models.InsertTodoParams{TripID: tripID, Title: in.Title, AssigneeID: in.AssigneeID, DueDate: dueTime(in.DueDate), CreatedBy: &uid})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	if in.AssigneeID != nil {
		notify(ctx, s.q, notifyParams{UserID: *in.AssigneeID, Type: "todo_assigned", ActorID: &uid, TripID: &tripID, SubjectID: &row.ID, Detail: &in.Title})
	}
	recordUsage(ctx, s.q, usageTodoAdded, tripID)
	return s.get(ctx, tripID, row.ID)
}

func (s *TodoService) get(ctx context.Context, tripID, id uuid.UUID) (*types.Todo, error) {
	rows, err := s.q.ListTodos(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	for _, r := range rows {
		if r.ID == id {
			t := toTodo(r)
			return &t, nil
		}
	}
	return nil, apperror.NotFound("to-do not found")
}

func (s *TodoService) find(ctx context.Context, tripID, id uuid.UUID) (models.TripTodo, error) {
	t, err := s.q.GetTodo(ctx, models.GetTodoParams{ID: id, TripID: tripID})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, apperror.NotFound("to-do not found")
	}
	if err != nil {
		return t, apperror.FromDB(err)
	}
	return t, nil
}

// Update edits an item. Owners edit anything; collaborators edit any item (a shared list is
// everyone's to keep straight). Giving it to someone new tells them.
func (s *TodoService) Update(ctx context.Context, tripID, id, userID uuid.UUID, in types.TodoInput) (*types.Todo, error) {
	if _, _, err := requireContributor(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	cur, err := s.find(ctx, tripID, id)
	if err != nil {
		return nil, err
	}
	if err := s.validate(ctx, tripID, &in, cur.AssigneeID); err != nil {
		return nil, err
	}
	if err := s.q.UpdateTodo(ctx, models.UpdateTodoParams{ID: id, Title: in.Title, AssigneeID: in.AssigneeID, DueDate: dueTime(in.DueDate)}); err != nil {
		return nil, apperror.FromDB(err)
	}
	if in.AssigneeID != nil && (cur.AssigneeID == nil || *cur.AssigneeID != *in.AssigneeID) && cur.DoneAt == nil {
		uid := userID
		notify(ctx, s.q, notifyParams{UserID: *in.AssigneeID, Type: "todo_assigned", ActorID: &uid, TripID: &tripID, SubjectID: &id, Detail: &in.Title})
	}
	return s.get(ctx, tripID, id)
}

// SetDone ticks an item off or back on: owners, collaborators, and whoever it's given to.
func (s *TodoService) SetDone(ctx context.Context, tripID, id, userID uuid.UUID, done bool) (*types.Todo, error) {
	role, _, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	cur, err := s.find(ctx, tripID, id)
	if err != nil {
		return nil, err
	}
	if role != RoleOwner && role != RoleCollaborator && (cur.AssigneeID == nil || *cur.AssigneeID != userID) {
		return nil, apperror.Forbidden("only the person it's given to, collaborators or the owner can tick this off")
	}
	uid := userID
	if err := s.q.SetTodoDone(ctx, models.SetTodoDoneParams{ID: id, Done: done, DoneBy: &uid}); err != nil {
		return nil, apperror.FromDB(err)
	}
	return s.get(ctx, tripID, id)
}

// Delete removes an item: the owner, or the collaborator who added it.
func (s *TodoService) Delete(ctx context.Context, tripID, id, userID uuid.UUID) error {
	role, _, err := requireContributor(ctx, s.q, tripID, userID)
	if err != nil {
		return err
	}
	cur, err := s.find(ctx, tripID, id)
	if err != nil {
		return err
	}
	creator := uuid.Nil
	if cur.CreatedBy != nil {
		creator = *cur.CreatedBy
	}
	if !canModify(role, creator, userID) {
		return apperror.Forbidden("you can only delete to-dos you added")
	}
	if err := s.q.DeleteTodo(ctx, id); err != nil {
		return apperror.FromDB(err)
	}
	return nil
}
