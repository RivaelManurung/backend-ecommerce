// Package response writes the standard API envelope used across every endpoint.
package response

import (
	"errors"
	"net/http"

	"e-katalog/backend/internal/pkg/apperror"

	"github.com/gin-gonic/gin"
)

// Envelope is the success/meta wrapper. Error responses use ErrorEnvelope.
type Envelope struct {
	Success bool `json:"success"`
	Data    any  `json:"data"`
	Meta    any  `json:"meta,omitempty"`
}

type ErrorEnvelope struct {
	Success bool            `json:"success"`
	Error   *apperror.Error `json:"error"`
}

// OK writes 200 with data.
func OK(c *gin.Context, data any) { c.JSON(http.StatusOK, Envelope{Success: true, Data: data}) }

// Created writes 201 with data.
func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, Envelope{Success: true, Data: data})
}

// Paginated writes 200 with data and a meta block.
func Paginated(c *gin.Context, data any, meta any) {
	c.JSON(http.StatusOK, Envelope{Success: true, Data: data, Meta: meta})
}

// Fail maps any error to the error envelope. Non-apperror values become 500.
func Fail(c *gin.Context, err error) {
	var appErr *apperror.Error
	if !errors.As(err, &appErr) {
		appErr = apperror.Internal("")
	}
	c.JSON(appErr.Status, ErrorEnvelope{Success: false, Error: appErr})
}
