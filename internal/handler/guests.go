package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/utils/responder"
)

type GuestHandler struct {
	svc *service.GuestService
	log *zap.Logger
}

func NewGuestHandler() *GuestHandler {
	return &GuestHandler{svc: service.NewGuestService(), log: zap.L().Named("GuestHandler")}
}

// Link: GET /v1/trips/:id/guests/:guestId/link — the guest's private link code, made the first time (contributor+).
func (h *GuestHandler) Link(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	gid, err := pathID(c, "guestId")
	if err != nil {
		return err
	}
	res, err := h.svc.Link(c.Request().Context(), id, gid, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// ResetLink: POST /v1/trips/:id/guests/:guestId/link/reset — a new code; the old link stops working (owner).
func (h *GuestHandler) ResetLink(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	gid, err := pathID(c, "guestId")
	if err != nil {
		return err
	}
	res, err := h.svc.ResetLink(c.Request().Context(), id, gid, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// Page: GET /v1/public/guests/:code — what the guest sees from their link.
func (h *GuestHandler) Page(c echo.Context) error {
	res, err := h.svc.Page(c.Request().Context(), c.Param("code"))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// Cover: GET /v1/public/guests/:code/cover — the trip's uploaded cover, streamed so its address stays private.
func (h *GuestHandler) Cover(c echo.Context) error {
	body, ct, err := h.svc.Cover(c.Request().Context(), c.Param("code"))
	if err != nil {
		return err
	}
	defer body.Close()
	c.Response().Header().Set("Cache-Control", "private, max-age=300")
	return c.Stream(http.StatusOK, ct, body)
}
