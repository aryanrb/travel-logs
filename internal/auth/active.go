package auth

import (
	"context"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"travel-service/internal/utils/apperror"
)

// StatusFunc reports whether a user is a moderator and their account status.
// It is injected so this package keeps no database dependency.
type StatusFunc = func(ctx context.Context, userID uuid.UUID) (isModerator bool, status string, err error)

// RequireActiveUser refuses requests from suspended users, or from users that no
// longer exist. Mount it after Middleware.
func RequireActiveUser(status StatusFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			_, st, err := status(c.Request().Context(), UserID(c))
			if err != nil {
				return err
			}
			if st == "suspended" {
				return apperror.Unauthorized("This account has been suspended.")
			}
			return next(c)
		}
	}
}

// RequireModerator refuses requests from users who are not moderators.
// Mount it after Middleware.
func RequireModerator(status StatusFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			isMod, _, err := status(c.Request().Context(), UserID(c))
			if err != nil {
				return err
			}
			if !isMod {
				return apperror.Forbidden("Moderators only.")
			}
			return next(c)
		}
	}
}
