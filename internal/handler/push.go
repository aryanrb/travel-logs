package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/types"
	"travel-service/internal/utils/responder"
)

type PushHandler struct {
	svc *service.PushService
}

func NewPushHandler() *PushHandler {
	return &PushHandler{svc: service.NewPushService()}
}

func (h *PushHandler) Key(c echo.Context) error {
	return responder.JSONResponse(c, h.svc.Key(), http.StatusOK)
}

func (h *PushHandler) Subscribe(c echo.Context) error {
	var in types.PushSubscriptionInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.Subscribe(c.Request().Context(), auth.UserID(c), in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "ok", http.StatusOK)
}

func (h *PushHandler) Unsubscribe(c echo.Context) error {
	var in types.PushUnsubscribeInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.Unsubscribe(c.Request().Context(), auth.UserID(c), in.Endpoint); err != nil {
		return err
	}
	return responder.JSONResponse(c, "ok", http.StatusOK)
}
