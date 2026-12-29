package handlers

import (
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"travel-service/config"
	service "travel-service/internal/services"
	"travel-service/internal/utils/apperror"
	"travel-service/internal/utils/responder"
)

type RemindersHandler struct {
	svc *service.RemindersService
}

func NewRemindersHandler() *RemindersHandler {
	return &RemindersHandler{svc: service.NewRemindersService()}
}

// Run sends due reminders now, for an external cron (hosts that sleep when idle don't tick).
// Needs `X-Cron-Secret: $CRON_SECRET`; without CRON_SECRET configured the route doesn't exist.
func (h *RemindersHandler) Run(c echo.Context) error {
	secret := config.Env.CronSecret
	if secret == "" {
		return apperror.NotFound("not found")
	}
	if subtle.ConstantTimeCompare([]byte(c.Request().Header.Get("X-Cron-Secret")), []byte(secret)) != 1 {
		return apperror.Unauthorized("bad cron secret")
	}
	counts, err := h.svc.Run(c.Request().Context(), time.Now())
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, counts, http.StatusOK)
}
