package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/utils/responder"
)

type CardHandler struct {
	svc *service.CardService
	log *zap.Logger
}

func NewCardHandler() *CardHandler {
	return &CardHandler{svc: service.NewCardService(), log: zap.L().Named("CardHandler")}
}

// Show: GET /v1/trips/:id/card-link — the trip's card code, or 404 when it has none (viewer+).
func (h *CardHandler) Show(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.Get(c.Request().Context(), id, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// Create: POST /v1/trips/:id/card-link — the trip's card code, made the first time (viewer+, trip ended).
func (h *CardHandler) Create(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.GetOrCreate(c.Request().Context(), id, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// TurnOff: DELETE /v1/trips/:id/card-link — the card link stops working (owner).
func (h *CardHandler) TurnOff(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.TurnOff(c.Request().Context(), id, auth.UserID(c)); err != nil {
		return err
	}
	return responder.JSONResponse(c, "ok", http.StatusOK)
}

// Get: GET /v1/public/cards/:code — what a trip card shows (public).
func (h *CardHandler) Get(c echo.Context) error {
	res, err := h.svc.Headline(c.Request().Context(), c.Param("code"))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// Cover: GET /v1/public/cards/:code/cover — the card's uploaded cover as an image (public).
func (h *CardHandler) Cover(c echo.Context) error {
	body, ct, err := h.svc.Cover(c.Request().Context(), c.Param("code"))
	if err != nil {
		return err
	}
	defer body.Close()
	c.Response().Header().Set("Cache-Control", "public, max-age=300")
	return c.Stream(http.StatusOK, ct, body)
}
