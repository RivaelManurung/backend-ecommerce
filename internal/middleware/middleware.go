// Package middleware holds cross-cutting Gin handlers: recovery, auth, and RBAC.
package middleware

import (
	"net/http"
	"strings"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/pkg/apperror"
	"e-katalog/backend/internal/pkg/response"
	"e-katalog/backend/internal/pkg/security"

	"github.com/gin-gonic/gin"
)

const ctxUserKey = "currentUser"

// Recovery converts panics into a 500 error envelope.
func Recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				if !c.Writer.Written() {
					response.Fail(c, apperror.Internal(""))
				}
				c.Abort()
			}
		}()
		c.Next()
	}
}

// NotFound is the catch-all for unmatched routes.
func NotFound() gin.HandlerFunc {
	return func(c *gin.Context) {
		response.Fail(c, apperror.NotFound("Route not found"))
	}
}

// CORS allows the configured origins and the headers the SPA needs.
func CORS(allowed []string) gin.HandlerFunc {
	set := make(map[string]struct{}, len(allowed))
	for _, o := range allowed {
		set[o] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if _, ok := set[origin]; ok {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Vary", "Origin")
			}
		}
		c.Header("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization,Content-Type")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

// Auth verifies the bearer token, loads the user, and stores it in context.
func Auth(secret string, users domain.UserRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token := ""
		if parts := strings.SplitN(header, " ", 2); len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			token = strings.TrimSpace(parts[1])
		}
		if token == "" {
			response.Fail(c, apperror.Unauthorized("Missing or malformed authorization header"))
			c.Abort()
			return
		}
		claims, err := security.VerifyToken(secret, token, time.Now())
		if err != nil {
			response.Fail(c, apperror.Unauthorized("Invalid or expired token"))
			c.Abort()
			return
		}
		user, err := users.GetByID(c.Request.Context(), claims.Sub)
		if err != nil || !user.Active {
			response.Fail(c, apperror.Unauthorized("Account is no longer active"))
			c.Abort()
			return
		}
		c.Set(ctxUserKey, user)
		c.Next()
	}
}

// RequireRole ensures the authenticated user has one of the allowed roles.
func RequireRole(roles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(c *gin.Context) {
		user := CurrentUser(c)
		if user == nil {
			response.Fail(c, apperror.Unauthorized("Authentication required"))
			c.Abort()
			return
		}
		if _, ok := allowed[user.Role]; !ok {
			response.Fail(c, apperror.Forbidden("You do not have permission to perform this action"))
			c.Abort()
			return
		}
		c.Next()
	}
}

// CurrentUser returns the authenticated user, or nil.
func CurrentUser(c *gin.Context) *domain.User {
	if v, ok := c.Get(ctxUserKey); ok {
		if u, ok := v.(*domain.User); ok {
			return u
		}
	}
	return nil
}

// ActorFrom builds an audit Actor from the request context.
func ActorFrom(c *gin.Context) domain.Actor {
	if u := CurrentUser(c); u != nil {
		return domain.Actor{ID: u.ID, Email: u.Email}
	}
	return domain.Actor{}
}
