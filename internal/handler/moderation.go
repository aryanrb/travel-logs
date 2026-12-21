package handlers

import (
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
	"travel-service/internal/utils/responder"
)

type ModerationHandler struct {
	svc     *service.ModerationService
	appeals *service.AppealService
	log     *zap.Logger
}

func NewModerationHandler() *ModerationHandler {
	return &ModerationHandler{
		svc:     service.NewModerationService(),
		appeals: service.NewAppealService(),
		log:     zap.L().Named("ModerationHandler"),
	}
}

func (h *ModerationHandler) Reports(c echo.Context) error {
	res, err := h.svc.ListReports(c.Request().Context(), c.QueryParam("status"))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *ModerationHandler) Resolve(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.ResolveReportInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.Resolve(c.Request().Context(), auth.UserID(c), id, in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "resolved", http.StatusOK)
}

func (h *ModerationHandler) Latest(c echo.Context) error {
	var before *time.Time
	if s := c.QueryParam("before"); s != "" {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return apperror.UnprocessableEntity("before must be an RFC3339 time")
		}
		before = &t
	}
	res, err := h.svc.Latest(c.Request().Context(), before)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *ModerationHandler) UnpublishTrip(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.UnpublishTrip(c.Request().Context(), auth.UserID(c), id); err != nil {
		return err
	}
	return responder.JSONResponse(c, "unpublished", http.StatusOK)
}

func (h *ModerationHandler) DeleteComment(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.DeleteComment(c.Request().Context(), auth.UserID(c), id); err != nil {
		return err
	}
	return responder.JSONResponse(c, "deleted", http.StatusOK)
}

func (h *ModerationHandler) Suspend(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.RestrictInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.Suspend(c.Request().Context(), auth.UserID(c), id, in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "suspended", http.StatusOK)
}

func (h *ModerationHandler) Lift(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Lift(c.Request().Context(), auth.UserID(c), id); err != nil {
		return err
	}
	return responder.JSONResponse(c, "lifted", http.StatusOK)
}

func (h *ModerationHandler) Ban(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.RestrictInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.Ban(c.Request().Context(), auth.UserID(c), id, in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "banned", http.StatusOK)
}

func (h *ModerationHandler) Unban(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := h.svc.Unban(c.Request().Context(), auth.UserID(c), id); err != nil {
		return err
	}
	return responder.JSONResponse(c, "unbanned", http.StatusOK)
}

func (h *ModerationHandler) History(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.History(c.Request().Context(), id)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *ModerationHandler) Appeals(c echo.Context) error {
	res, err := h.svc.ListAppeals(c.Request().Context())
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *ModerationHandler) RejectAppeal(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.RejectAppealInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.RejectAppeal(c.Request().Context(), auth.UserID(c), id, in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "rejected", http.StatusOK)
}

// Appeal is the suspended user's own appeal (not a moderator route).
func (h *ModerationHandler) Appeal(c echo.Context) error {
	var in types.AppealInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.appeals.Submit(c.Request().Context(), auth.UserID(c), in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "appeal sent", http.StatusCreated)
}
