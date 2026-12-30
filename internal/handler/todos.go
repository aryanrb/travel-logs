package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
	"travel-service/internal/utils/responder"
)

type TodoHandler struct{ svc *service.TodoService }

func NewTodoHandler() *TodoHandler { return &TodoHandler{svc: service.NewTodoService()} }

func (h *TodoHandler) List(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.List(c.Request().Context(), id, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *TodoHandler) Create(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var in types.TodoInput
	if err := c.Bind(&in); err != nil {
		return apperror.BadRequest("invalid request body")
	}
	res, err := h.svc.Create(c.Request().Context(), id, auth.UserID(c), in)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusCreated)
}

func (h *TodoHandler) Update(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	todo, err := pathID(c, "todoId")
	if err != nil {
		return err
	}
	var in types.TodoInput
	if err := c.Bind(&in); err != nil {
		return apperror.BadRequest("invalid request body")
	}
	res, err := h.svc.Update(c.Request().Context(), id, todo, auth.UserID(c), in)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *TodoHandler) SetDone(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	todo, err := pathID(c, "todoId")
	if err != nil {
		return err
	}
	var in struct {
		Done *bool `json:"done"`
	}
	if err := c.Bind(&in); err != nil || in.Done == nil {
		return apperror.BadRequest("send {\"done\": true|false}")
	}
	res, err := h.svc.SetDone(c.Request().Context(), id, todo, auth.UserID(c), *in.Done)
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}

func (h *TodoHandler) Delete(c echo.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	todo, err := pathID(c, "todoId")
	if err != nil {
		return err
	}
	if err := h.svc.Delete(c.Request().Context(), id, todo, auth.UserID(c)); err != nil {
		return err
	}
	return responder.JSONResponse(c, "deleted", http.StatusOK)
}
