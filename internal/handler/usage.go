package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"

	service "travel-service/internal/services"
	"travel-service/internal/utils/responder"
)

type UsageHandler struct{ svc *service.UsageService }

func NewUsageHandler() *UsageHandler { return &UsageHandler{svc: service.NewUsageService()} }

// Report: GET /v1/mod/usage (moderators).
func (h *UsageHandler) Report(c echo.Context) error {
	res, err := h.svc.Report(c.Request().Context())
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}
