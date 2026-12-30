package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
	"google.golang.org/api/idtoken"

	"travel-service/config"
	"travel-service/internal/auth"
	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

type UserService struct {
	q   *models.Queries
	db  *pgxpool.Pool
	log *zap.Logger
}

func NewUserService() *UserService {
	return &UserService{q: models.New(db.Client), db: db.Client, log: zap.L().Named("UserService")}
}

var errBanned = apperror.Forbidden("This account has been banned.")

// Status reports whether a user is a moderator and their account status.
// A missing user is treated as an invalid token subject.
func (s *UserService) Status(ctx context.Context, userID uuid.UUID) (isModerator bool, status string, err error) {
	st, err := s.q.GetUserStatus(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, "", apperror.Unauthorized("invalid token subject")
		}
		return false, "", apperror.FromDB(err)
	}
	return st.IsModerator, st.AccountStatus, nil
}

func publicUser(u models.User) types.PublicUser {
	return types.PublicUser{ID: u.ID, Name: u.Name, Email: u.Email, PhotoURL: u.PhotoUrl, Bio: u.Bio}
}

// maxBioLen bounds a profile bio.
const maxBioLen = 160

// normalizeHTTPSURL trims an optional image URL: an empty value clears it (→ nil,
// stored NULL) so a removed photo stays removed; a non-empty value must be an
// https:// link (images are uploaded to ImageKit; we only store the address).
func normalizeHTTPSURL(p *string) (*string, error) {
	if p == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*p)
	if s == "" {
		return nil, nil
	}
	if !strings.HasPrefix(s, "https://") {
		return nil, apperror.UnprocessableEntity("image URL must be an https:// link")
	}
	return &s, nil
}

// normalizeBio trims an optional bio: empty clears it; capped at maxBioLen.
func normalizeBio(p *string) (*string, error) {
	if p == nil {
		return nil, nil
	}
	s := strings.TrimSpace(*p)
	if s == "" {
		return nil, nil
	}
	if len([]rune(s)) > maxBioLen {
		return nil, apperror.UnprocessableEntity("bio must be at most 160 characters")
	}
	return &s, nil
}

func (s *UserService) Register(ctx context.Context, in types.RegisterInput) (*types.AuthResponse, error) {
	in.Email = strings.TrimSpace(strings.ToLower(in.Email))
	if in.Email == "" || !strings.Contains(in.Email, "@") {
		return nil, apperror.UnprocessableEntity("a valid email is required")
	}
	if len(in.Password) < 8 {
		return nil, apperror.UnprocessableEntity("password must be at least 8 characters")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, apperror.UnprocessableEntity("name is required")
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, apperror.Internal("could not hash password")
	}
	u, err := s.q.InsertUser(ctx, models.InsertUserParams{Email: in.Email, PasswordHash: hash, Name: in.Name})
	if err != nil {
		return nil, apperror.FromDB(err) // unique violation -> Conflict
	}
	return s.authResponse(u)
}

func (s *UserService) Login(ctx context.Context, in types.LoginInput) (*types.AuthResponse, error) {
	email := strings.TrimSpace(strings.ToLower(in.Email))
	u, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.Unauthorized("invalid email or password")
		}
		return nil, apperror.FromDB(err)
	}
	if !auth.CheckPassword(u.PasswordHash, in.Password) {
		return nil, apperror.Unauthorized("invalid email or password")
	}
	if u.AccountStatus == "banned" {
		return nil, errBanned
	}
	return s.authResponse(u)
}

// LoginWithGoogle verifies a Google ID token and logs the user in, creating the
// account on first sign-in (login and sign up are the same call). The token's
// signature, issuer, expiry and audience are checked by idtoken.Validate against
// Google's keys; we then trust the verified email as the account key.
func (s *UserService) LoginWithGoogle(ctx context.Context, in types.GoogleLoginInput) (*types.AuthResponse, error) {
	if config.Env.GoogleClientID == "" {
		return nil, apperror.Internal("google sign-in is not configured")
	}
	if strings.TrimSpace(in.IDToken) == "" {
		return nil, apperror.UnprocessableEntity("id_token is required")
	}
	payload, err := idtoken.Validate(ctx, in.IDToken, config.Env.GoogleClientID)
	if err != nil {
		return nil, apperror.Unauthorized("invalid google token")
	}
	email, name, photo, err := googleClaims(payload.Claims)
	if err != nil {
		return nil, err
	}
	u, err := s.q.UpsertGoogleUser(ctx, models.UpsertGoogleUserParams{Email: email, Name: name, PhotoUrl: photo})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	if u.AccountStatus == "banned" {
		return nil, errBanned
	}
	return s.authResponse(u)
}

// googleClaims pulls the fields we need from a verified ID token's claims and
// rejects tokens whose email Google has not itself verified.
func googleClaims(claims map[string]any) (email, name string, photo *string, err error) {
	verified, _ := claims["email_verified"].(bool)
	email, _ = claims["email"].(string)
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || !verified {
		return "", "", nil, apperror.Unauthorized("google account email is not verified")
	}
	name, _ = claims["name"].(string)
	if strings.TrimSpace(name) == "" {
		name = email // fall back to email as display name when Google omits it
	}
	if p, _ := claims["picture"].(string); strings.HasPrefix(p, "https://") {
		photo = &p
	}
	return email, name, photo, nil
}

func (s *UserService) authResponse(u models.User) (*types.AuthResponse, error) {
	token, err := auth.GenerateToken(u.ID)
	if err != nil {
		return nil, apperror.Internal("could not issue token")
	}
	return &types.AuthResponse{Token: token, User: publicUser(u)}, nil
}

func (s *UserService) Me(ctx context.Context, userID uuid.UUID) (*types.PublicUser, error) {
	u, err := s.q.GetUserByID(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	pu := publicUser(u)
	pu.IsModerator = &u.IsModerator
	pu.PaymentQR, pu.PaymentNote = u.PaymentQr, u.PaymentNote
	pu.CreatedAt = &u.CreatedAt
	if pu.Restriction, err = NewAppealService().MyRestriction(ctx, userID); err != nil {
		return nil, err
	}
	return &pu, nil
}

func (s *UserService) UpdateProfile(ctx context.Context, userID uuid.UUID, in types.UpdateProfileInput) error {
	if strings.TrimSpace(in.Name) == "" {
		return apperror.UnprocessableEntity("name is required")
	}
	photo, err := normalizeHTTPSURL(in.PhotoURL)
	if err != nil {
		return err
	}
	bio, err := normalizeBio(in.Bio)
	if err != nil {
		return err
	}
	// A field changes only when it was sent: nil (omitted) leaves it untouched;
	// "" normalises to nil here and clears it; a value sets it.
	return apperror.FromDBOrNil(s.q.UpdateUserProfile(ctx, models.UpdateUserProfileParams{
		Name:     in.Name,
		SetPhoto: in.PhotoURL != nil, PhotoUrl: photo,
		SetBio: in.Bio != nil, Bio: bio,
		ID: userID,
	}))
}

// maxPaymentNoteLen bounds the payment note ("Khalti 98XXXXXXXX").
const maxPaymentNoteLen = 120

// SetPayment saves how the caller likes to be paid back. Both fields are replaced; empty clears.
func (s *UserService) SetPayment(ctx context.Context, userID uuid.UUID, in types.PaymentInput) error {
	qr, err := normalizeHTTPSURL(in.PaymentQR)
	if err != nil {
		return err
	}
	var note *string
	if in.PaymentNote != nil {
		if n := strings.TrimSpace(*in.PaymentNote); n != "" {
			if utf8.RuneCountInString(n) > maxPaymentNoteLen {
				return apperror.UnprocessableEntity(fmt.Sprintf("keep the payment note to %d characters", maxPaymentNoteLen))
			}
			note = &n
		}
	}
	return apperror.FromDBOrNil(s.q.SetUserPayment(ctx, models.SetUserPaymentParams{PaymentQr: qr, PaymentNote: note, ID: userID}))
}

// TripPaymentDetails is how the trip's members like to be paid back, for anyone on the trip.
func (s *UserService) TripPaymentDetails(ctx context.Context, tripID, userID uuid.UUID) ([]types.PaymentDetails, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	rows, err := s.q.TripPaymentDetails(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := make([]types.PaymentDetails, len(rows))
	for i, r := range rows {
		out[i] = types.PaymentDetails{UserID: r.UserID, PaymentQR: r.PaymentQr, PaymentNote: r.PaymentNote}
	}
	return out, nil
}
