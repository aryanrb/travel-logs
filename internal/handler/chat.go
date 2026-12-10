package handlers

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
	"go.uber.org/zap"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
	"travel-service/internal/utils/responder"
)

type ChatHandler struct {
	svc *service.ChatService
	log *zap.Logger
}

func NewChatHandler() *ChatHandler {
	return &ChatHandler{svc: service.NewChatService(), log: zap.L().Named("ChatHandler")}
}

// seqParam reads an optional `after`/`before` cursor.
func seqParam(c echo.Context, name string) (*int64, error) {
	v := c.QueryParam(name)
	if v == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return nil, apperror.UnprocessableEntity(name + " must be a message seq")
	}
	return &n, nil
}

func (h *ChatHandler) List(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	after, err := seqParam(c, "after")
	if err != nil {
		return err
	}
	before, err := seqParam(c, "before")
	if err != nil {
		return err
	}
	res, err := h.svc.List(c.Request().Context(), id, auth.UserID(c), after, before)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *ChatHandler) Post(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.ChatPostInput
	if err := bind(c, &in); err != nil {
		return err
	}
	res, err := h.svc.Post(c.Request().Context(), id, auth.UserID(c), in)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusCreated)
}

func (h *ChatHandler) Delete(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	mid, err := pathID(c, "messageId")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id, mid, auth.UserID(c)); err != nil {
		return err
	}
	return responder.JSONResponse(c, "deleted", http.StatusOK)
}

func (h *ChatHandler) MarkRead(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.ChatReadInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.MarkRead(c.Request().Context(), id, auth.UserID(c), in.Seq); err != nil {
		return err
	}
	return responder.JSONResponse(c, "read", http.StatusOK)
}
