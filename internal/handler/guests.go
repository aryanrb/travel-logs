package handlers

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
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
	// A signed-in visitor is told apart (already on the trip, or removed), so the page can hide its join button.
	res, err := h.svc.Page(c.Request().Context(), c.Param("code"), auth.OptionalUserID(c))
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

// Join: POST /v1/guests/:code/join — the signed-in person takes over the guest's spot. 409 when already
// on the trip, 403 when removed from it.
func (h *GuestHandler) Join(c echo.Context) error {
	tripID, err := h.svc.Join(c.Request().Context(), c.Param("code"), auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, types.GuestJoinResult{TripID: tripID}, http.StatusOK)
}

// Merge: POST /v1/trips/:id/guests/:guestId/merge {user_id} — hand a guest's records to someone on the trip (owner).
func (h *GuestHandler) Merge(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	gid, err := pathID(c, "guestId")
	if err != nil {
		return err
	}
	var in types.GuestMergeInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if in.UserID == uuid.Nil {
		return apperror.BadRequest("choose who to merge them into")
	}
	if err := h.svc.Merge(c.Request().Context(), id, gid, in.UserID, auth.UserID(c)); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// Joins: GET /v1/trips/:id/guest-joins — guests who joined from their link, not undone (owner).
func (h *GuestHandler) Joins(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.ListJoins(c.Request().Context(), id, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

// Undo: POST /v1/trips/:id/guest-joins/:joinId/undo — give the spot back to the guest (owner).
func (h *GuestHandler) Undo(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	jid, err := pathID(c, "joinId")
	if err != nil {
		return err
	}
	if err := h.svc.Undo(c.Request().Context(), id, jid, auth.UserID(c)); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// QR: GET /v1/public/guests/:code/qr/:n — pay line n's uploaded payment QR, streamed so its address stays private.
func (h *GuestHandler) QR(c echo.Context) error {
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil {
		return apperror.NotFound("there's no QR code here")
	}
	body, ct, err := h.svc.QR(c.Request().Context(), c.Param("code"), n)
	if err != nil {
		return err
	}
	defer body.Close()
	c.Response().Header().Set("Cache-Control", "private, no-store")
	return c.Stream(http.StatusOK, ct, body)
}
