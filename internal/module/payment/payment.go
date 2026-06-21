// Package payment exposes the payment webhook. A real gateway (Midtrans/Xendit)
// POSTs here when a transaction settles; the body is authenticated with an
// HMAC-SHA256 signature so it can't be forged. Until a gateway is wired, an
// operator can replay a correctly-signed request to confirm a manual transfer.
package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

const maxWebhookBody = 1 << 20 // 1 MiB

// orderPayer is the slice of the order service this package needs.
type orderPayer interface {
	MarkPaid(ctx context.Context, reference string) (*domain.Order, error)
}

type webhookPayload struct {
	Reference string `json:"reference"`
	Status    string `json:"status"`
}

type Handler struct {
	secret string
	orders orderPayer
}

func NewHandler(secret string, orders orderPayer) *Handler {
	return &Handler{secret: secret, orders: orders}
}

// Webhook verifies the HMAC signature, then settles the referenced order when
// the provider reports a successful payment.
func (h *Handler) Webhook(c *gin.Context) {
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, maxWebhookBody))
	if err != nil {
		response.Fail(c, apperror.BadRequest("Cannot read request body"))
		return
	}
	if !validSignature(h.secret, raw, c.GetHeader("X-Signature")) {
		response.Fail(c, apperror.Unauthorized("Invalid webhook signature"))
		return
	}
	var p webhookPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.Reference == "" || p.Status == "" {
		response.Fail(c, apperror.Validation("reference and status are required", nil))
		return
	}
	if p.Status != "paid" && p.Status != "settlement" && p.Status != "capture" {
		// Acknowledge non-success events without changing the order.
		response.OK(c, gin.H{"message": "ignored", "status": p.Status})
		return
	}
	if _, err := h.orders.MarkPaid(c.Request.Context(), p.Reference); err != nil {
		response.Fail(c, err)
		return
	}
	response.OK(c, gin.H{"message": "payment recorded"})
}

// validSignature compares X-Signature against HMAC-SHA256(secret, rawBody).
func validSignature(secret string, body []byte, provided string) bool {
	if provided == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

// Sign is exposed for tests/operators to produce a valid X-Signature for a body.
func Sign(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Register mounts the webhook on the public group.
func (h *Handler) Register(public *gin.RouterGroup) {
	public.POST("/payments/webhook", h.Webhook)
}
