package auth

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"e-katalog/backend/internal/domain"
	"e-katalog/backend/internal/module/auditlog"
	"e-katalog/backend/internal/pkg/id"
	"e-katalog/backend/internal/pkg/security"
	"e-katalog/backend/internal/store/memory"
)

type capMailer struct{ url string }

func (m *capMailer) SendPasswordReset(_ context.Context, _, resetURL string) error {
	m.url = resetURL
	return nil
}

func newAuthService(t *testing.T) (*Service, *capMailer, domain.UserRepository) {
	t.Helper()
	st := memory.New()
	audit := auditlog.NewService(st.AuditLogs())
	mailer := &capMailer{}
	svc := NewService(st.Users(), audit, "test-secret", time.Hour, nil, mailer, "http://localhost:3000")
	hash, _ := security.HashPassword("oldpass123")
	now := time.Now().UTC()
	_ = st.Users().Create(context.Background(), &domain.User{
		ID: id.New(), Name: "U", Email: "u@test.com", PasswordHash: hash,
		Role: domain.RoleCustomer, Active: true, CreatedAt: now, UpdatedAt: now,
	})
	return svc, mailer, st.Users()
}

func tokenFromURL(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	return u.Query().Get("token")
}

func TestForgotResetFlow(t *testing.T) {
	ctx := context.Background()
	svc, mailer, users := newAuthService(t)

	// Unknown email → no error, no mail (no enumeration).
	if err := svc.ForgotPassword(ctx, "nobody@test.com"); err != nil {
		t.Fatalf("forgot unknown: %v", err)
	}
	if mailer.url != "" {
		t.Fatal("should not email an unknown address")
	}

	// Known email → reset link emailed.
	if err := svc.ForgotPassword(ctx, "U@test.com"); err != nil {
		t.Fatalf("forgot known: %v", err)
	}
	token := tokenFromURL(t, mailer.url)
	if token == "" {
		t.Fatal("no token in reset link")
	}

	// Reset with the token → succeeds, new password works for login.
	if err := svc.ResetPassword(ctx, token, "newpass456"); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if _, err := svc.Login(ctx, LoginRequest{Email: "u@test.com", Password: "newpass456"}); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
	if _, err := svc.Login(ctx, LoginRequest{Email: "u@test.com", Password: "oldpass123"}); err == nil {
		t.Fatal("old password should no longer work")
	}

	// Token is single-use: reusing it fails.
	if err := svc.ResetPassword(ctx, token, "another789"); err == nil {
		t.Fatal("reused token should be rejected")
	}

	// Malformed token → rejected.
	if err := svc.ResetPassword(ctx, "garbage", "another789"); err == nil {
		t.Fatal("malformed token should be rejected")
	}

	// Expired token → rejected.
	_ = svc.ForgotPassword(ctx, "u@test.com")
	token2 := tokenFromURL(t, mailer.url)
	uid, _, _ := strings.Cut(token2, ".")
	u, _ := users.GetByID(ctx, uid)
	past := time.Now().Add(-time.Minute)
	u.ResetExpiry = &past
	_ = users.Update(ctx, u)
	if err := svc.ResetPassword(ctx, token2, "expired000"); err == nil {
		t.Fatal("expired token should be rejected")
	}
}
