package auth

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"travel-service/internal/utils/apperror"
)

// StatusFunc reports whether a user is a moderator and their account status.
// It is injected so this package keeps no database dependency.
type StatusFunc = func(ctx context.Context, userID uuid.UUID) (isModerator bool, status string, err error)

// RequireActiveUser refuses banned users (401, so the web app signs them out)
// and users that no longer exist. A suspended user may only read (GET/HEAD) or
// call a route in allowWhileSuspended, keyed "METHOD " + the echo route template
// (c.Path()). Mount it after Middleware.
func RequireActiveUser(status StatusFunc, allowWhileSuspended map[string]bool) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			_, st, err := status(c.Request().Context(), UserID(c))
			if err != nil {
				return err
			}
			switch st {
			case "banned":
				return apperror.Unauthorized("This account has been banned.")
			case "suspended":
				m := c.Request().Method
				if m != http.MethodGet && m != http.MethodHead && !allowWhileSuspended[m+" "+c.Path()] {
					return apperror.Forbidden("Your account is suspended.")
				}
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
