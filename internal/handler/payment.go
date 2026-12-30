package handlers

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"travel-service/internal/auth"
	service "travel-service/internal/services"
	"travel-service/internal/types"
	"travel-service/internal/utils/responder"
)

type PaymentHandler struct {
	svc *service.UserService
}

func NewPaymentHandler() *PaymentHandler {
	return &PaymentHandler{svc: service.NewUserService()}
}

// Set saves how the caller likes to be paid back (PUT /me/payment).
func (h *PaymentHandler) Set(c echo.Context) error {
	var in types.PaymentInput
	if err := bind(c, &in); err != nil {
		return err
	}
	if err := h.svc.SetPayment(c.Request().Context(), auth.UserID(c), in); err != nil {
		return err
	}
	return responder.JSONResponse(c, "ok", http.StatusOK)
}

// ForTrip lists how the trip's members like to be paid back (GET /trips/:id/payment-details).
func (h *PaymentHandler) ForTrip(c echo.Context) error {
	tripID, err := pathID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.svc.TripPaymentDetails(c.Request().Context(), tripID, auth.UserID(c))
	if err != nil {
		return err
	}
	return responder.JSONResponse(c, res, http.StatusOK)
}
