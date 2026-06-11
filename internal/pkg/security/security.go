// Package security provides password hashing (bcrypt) and stateless signed
// tokens (HMAC-SHA256) built only on the standard library + x/crypto.
package security

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// HashPassword returns a bcrypt hash of the plain password.
func HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword reports whether plain matches the bcrypt hash.
func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

// Claims is the token payload.
type Claims struct {
	Sub   string `json:"sub"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Exp   int64  `json:"exp"`
}

var (
	ErrInvalidToken = errors.New("invalid token")
	ErrExpiredToken = errors.New("token expired")
)

var enc = base64.RawURLEncoding

// SignToken creates a `payload.signature` token valid for ttl.
func SignToken(secret string, c Claims, ttl time.Duration, now time.Time) (string, error) {
	c.Exp = now.Add(ttl).Unix()
	payload, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	body := enc.EncodeToString(payload)
	sig := sign(secret, body)
	return body + "." + sig, nil
}

// VerifyToken validates the signature and expiry, returning the claims.
func VerifyToken(secret, token string, now time.Time) (Claims, error) {
	var claims Claims
	body, sig, ok := strings.Cut(token, ".")
	if !ok || body == "" || sig == "" {
		return claims, ErrInvalidToken
	}
	expected := sign(secret, body)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return claims, ErrInvalidToken
	}
	payload, err := enc.DecodeString(body)
	if err != nil {
		return claims, ErrInvalidToken
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return claims, ErrInvalidToken
	}
	if now.Unix() >= claims.Exp {
		return claims, ErrExpiredToken
	}
	return claims, nil
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return enc.EncodeToString(mac.Sum(nil))
}
