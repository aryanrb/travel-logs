package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/utils/apperror"
	"travel-service/internal/utils/responder"
)

type AlertSettingsHandler struct{ svc *service.AlertSettingsService }

func NewAlertSettingsHandler() *AlertSettingsHandler {
	return &AlertSettingsHandler{svc: service.NewAlertSettingsService()}
}

func (h *AlertSettingsHandler) Get(c echo.Context) error {
	res, err := h.svc.Get(c.Request().Context(), auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *AlertSettingsHandler) SetTypes(c echo.Context) error {
	var in struct {
		MutedTypes []string `json:"muted_types"`
	}
	if err := c.Bind(&in); err != nil {
		return apperror.BadRequest("invalid request body")
	}
	res, err := h.svc.SetMutedTypes(c.Request().Context(), auth.UserID(c), in.MutedTypes)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *AlertSettingsHandler) TripMuted(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.TripMuted(c.Request().Context(), id, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *AlertSettingsHandler) MuteTrip(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in struct {
		Muted *bool `json:"muted"`
	}
	if err := c.Bind(&in); err != nil || in.Muted == nil {
		return apperror.BadRequest("send {\"muted\": true|false}")
	}
	res, err := h.svc.MuteTrip(c.Request().Context(), id, auth.UserID(c), *in.Muted)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}
